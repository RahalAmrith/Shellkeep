package main

import (
	"encoding/json"
	"errors"
	"strings"
	"time"
)

type Group struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Color    string   `json:"color"`
	Jump     []string `json:"jump"`
	ParentID string   `json:"parentId"`
	JumpMode string   `json:"jumpMode"` // custom | direct | inherit (inherit = parent's effective chain)
}

func (s *Store) ListGroups() ([]Group, error) {
	rows, err := s.DB().Query(`SELECT id,name,color,jump,parent_id,jump_mode FROM groups ORDER BY name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Group{}
	for rows.Next() {
		var g Group
		var j string
		rows.Scan(&g.ID, &g.Name, &g.Color, &j, &g.ParentID, &g.JumpMode)
		json.Unmarshal([]byte(j), &g.Jump)
		if g.Jump == nil {
			g.Jump = []string{}
		}
		if g.JumpMode == "" {
			g.JumpMode = "custom"
		}
		out = append(out, g)
	}
	return out, nil
}

func (s *Store) groupMap() map[string]Group {
	m := map[string]Group{}
	gs, _ := s.ListGroups()
	for _, g := range gs {
		m[g.ID] = g
	}
	return m
}

// groupJump is the effective hop list of a group: custom → its own list,
// direct → none, inherit → the nearest ancestor's effective list.
func groupJump(id string, groups map[string]Group) []string {
	for depth := 0; depth < 32; depth++ {
		g, ok := groups[id]
		if !ok {
			return nil
		}
		switch g.JumpMode {
		case "direct":
			return nil
		case "inherit":
			if g.ParentID == "" {
				return nil
			}
			id = g.ParentID
			continue
		}
		return g.Jump
	}
	return nil
}

// effectiveJump resolves a host's inherit/direct/custom mode into the actual hop list.
func effectiveJump(h HostDTO, groups map[string]Group) []string {
	switch h.JumpMode {
	case "direct":
		return nil
	case "inherit":
		return groupJump(h.GroupID, groups)
	}
	return h.Jump
}

// isDescendant reports whether id is under (or equal to) ancestor.
func isDescendant(id, ancestor string, groups map[string]Group) bool {
	for depth := 0; id != "" && depth < 64; depth++ {
		if id == ancestor {
			return true
		}
		id = groups[id].ParentID
	}
	return false
}

func (s *Store) SaveGroup(g Group) (Group, error) {
	g.Name = strings.TrimSpace(g.Name)
	if g.Name == "" {
		return g, errors.New("group name is required")
	}
	if g.Color == "" {
		g.Color = "#5b8cff"
	}
	if g.Jump == nil {
		g.Jump = []string{}
	}
	gm := s.groupMap()
	if g.ParentID != "" {
		if _, ok := gm[g.ParentID]; !ok {
			return g, errors.New("parent group not found")
		}
		if g.ID != "" && isDescendant(g.ParentID, g.ID, gm) {
			return g, errors.New("a group cannot be moved inside itself or its own subgroup")
		}
	}
	switch g.JumpMode {
	case "custom", "direct":
	case "inherit":
		if g.ParentID == "" {
			g.JumpMode = "direct" // nothing to inherit from at top level
		}
	default:
		g.JumpMode = "custom"
	}
	if len(g.Jump) > 8 {
		return g, errors.New("jump chain too long (max 8 hops)")
	}
	for _, j := range g.Jump {
		h, err := s.Get(j)
		if err != nil {
			return g, errors.New("a jump host no longer exists")
		}
		if g.ID != "" && h.JumpMode == "inherit" && h.GroupID != "" && isDescendant(h.GroupID, g.ID, gm) {
			return g, errors.New("“" + h.Label + "” inherits this group's chain, so it cannot be a hop of that same chain")
		}
	}
	jb, _ := json.Marshal(g.Jump)
	if g.ID == "" {
		g.ID = newID()
		_, err := s.DB().Exec(`INSERT INTO groups(id,name,color,jump,created,parent_id,jump_mode) VALUES(?,?,?,?,?,?,?)`, g.ID, g.Name, g.Color, string(jb), time.Now().UnixMilli(), g.ParentID, g.JumpMode)
		return g, err
	}
	_, err := s.DB().Exec(`UPDATE groups SET name=?,color=?,jump=?,parent_id=?,jump_mode=? WHERE id=?`, g.Name, g.Color, string(jb), g.ParentID, g.JumpMode, g.ID)
	return g, err
}

// DeleteGroup keeps everything: subgroups and hosts move up to the parent, and
// anything that inherited this group's chain keeps the same effective chain as a
// custom list, so connections don't silently change route.
func (s *Store) DeleteGroup(id string) error {
	gm := s.groupMap()
	g, ok := gm[id]
	if !ok {
		return nil
	}
	eff := groupJump(id, gm)
	jb, _ := json.Marshal(eff)
	s.DB().Exec(`UPDATE hosts SET jump_mode='custom', jump=? WHERE group_id=? AND jump_mode='inherit'`, string(jb), id)
	s.DB().Exec(`UPDATE groups SET jump_mode='custom', jump=? WHERE parent_id=? AND jump_mode='inherit'`, string(jb), id)
	s.DB().Exec(`UPDATE hosts SET group_id=? WHERE group_id=?`, g.ParentID, id)
	s.DB().Exec(`UPDATE groups SET parent_id=? WHERE parent_id=?`, g.ParentID, id)
	_, err := s.DB().Exec(`DELETE FROM groups WHERE id=?`, id)
	return err
}

type GroupService struct{ St *Store }

func (g *GroupService) List() ([]Group, error)      { return g.St.ListGroups() }
func (g *GroupService) Save(x Group) (Group, error) { return g.St.SaveGroup(x) }
func (g *GroupService) Delete(id string) error      { return g.St.DeleteGroup(id) }
