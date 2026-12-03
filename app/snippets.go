package main

import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"
)

type Snippet struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Body   string   `json:"body"`
	Tags   []string `json:"tags"`
	Danger []string `json:"danger"`
}

var dangerRules = []struct {
	re  *regexp.Regexp
	why string
}{
	{regexp.MustCompile(`\brm\s+(-[a-zA-Z]*[rf][a-zA-Z]*\s+)+(/|~|\*|\$HOME)`), "recursive delete of a broad path"},
	{regexp.MustCompile(`\bmkfs(\.\w+)?\b`), "formats a filesystem"},
	{regexp.MustCompile(`\bdd\s+[^|;]*\bof=/dev/`), "writes directly to a device"},
	{regexp.MustCompile(`>\s*/dev/(sd|nvme|vd|xvd)`), "overwrites a disk device"},
	{regexp.MustCompile(`:\(\)\s*\{\s*:\|:&\s*\};:`), "fork bomb"},
	{regexp.MustCompile(`\b(shutdown|reboot|poweroff|halt|init\s+[06])\b`), "shuts down or reboots the machine"},
	{regexp.MustCompile(`\bchmod\s+(-R\s+)?[0-7]*777\s+/`), "world-writable permissions on /"},
	{regexp.MustCompile(`(?i)\bdrop\s+(database|table)\b`), "drops database objects"},
	{regexp.MustCompile(`\bsystemctl\s+(stop|disable|mask)\b`), "stops or disables a service"},
	{regexp.MustCompile(`\b(curl|wget)\b[^|]*\|\s*(sudo\s+)?(ba)?sh\b`), "pipes a download into a shell"},
	{regexp.MustCompile(`\bkillall\b|\bkill\s+-9\s+(-1|1)\b`), "kills many processes"},
}

func dangerOf(body string) []string {
	out := []string{}
	for _, r := range dangerRules {
		if r.re.MatchString(body) {
			out = append(out, r.why)
		}
	}
	return out
}

var starterSnippets = []Snippet{
	{Name: "Disk usage", Body: "df -hT | sort -k6 -r | head", Tags: []string{"system"}},
	{Name: "Memory & load", Body: "free -h; uptime", Tags: []string{"system"}},
	{Name: "Top memory processes", Body: "ps aux --sort=-%mem | head -n 10", Tags: []string{"system"}},
	{Name: "Tail syslog", Body: "sudo journalctl -f -n {{lines|50}}", Tags: []string{"logs"}},
	{Name: "Service status", Body: "systemctl status {{service}} --no-pager", Tags: []string{"services"}},
	{Name: "Restart service", Body: "sudo systemctl restart {{service}}", Tags: []string{"services"}},
	{Name: "Listening ports", Body: "ss -tulpn", Tags: []string{"network"}},
	{Name: "Find large files", Body: "sudo find {{path|/var}} -type f -size +{{size|100M}} -exec ls -lh {} + 2>/dev/null | head -20", Tags: []string{"system"}},
}

func (s *Store) seedSnippets() {
	for _, sn := range starterSnippets {
		s.SaveSnippet(sn)
	}
}

func (s *Store) ListSnippets() ([]Snippet, error) {
	rows, err := s.DB().Query(`SELECT id,name,body,tags FROM snippets ORDER BY name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Snippet{}
	for rows.Next() {
		var sn Snippet
		var tags string
		rows.Scan(&sn.ID, &sn.Name, &sn.Body, &tags)
		sn.Tags = splitTags(tags)
		sn.Danger = dangerOf(sn.Body)
		out = append(out, sn)
	}
	return out, nil
}

func splitTags(j string) []string {
	var out []string
	json.Unmarshal([]byte(j), &out)
	if out == nil {
		out = []string{}
	}
	return out
}

func (s *Store) SaveSnippet(sn Snippet) (Snippet, error) {
	sn.Name, sn.Body = strings.TrimSpace(sn.Name), strings.TrimRight(sn.Body, "\n\r ")
	if sn.Name == "" || sn.Body == "" {
		return sn, errors.New("name and command are required")
	}
	tb, _ := json.Marshal(sn.Tags)
	tags := string(tb)
	if sn.ID == "" {
		sn.ID = newID()
		_, err := s.DB().Exec(`INSERT INTO snippets(id,name,body,tags,created) VALUES(?,?,?,?,?)`, sn.ID, sn.Name, sn.Body, tags, time.Now().UnixMilli())
		sn.Danger = dangerOf(sn.Body)
		return sn, err
	}
	_, err := s.DB().Exec(`UPDATE snippets SET name=?,body=?,tags=? WHERE id=?`, sn.Name, sn.Body, tags, sn.ID)
	sn.Danger = dangerOf(sn.Body)
	return sn, err
}

func (s *Store) DeleteSnippet(id string) error {
	_, err := s.DB().Exec(`DELETE FROM snippets WHERE id=?`, id)
	return err
}

type SnippetService struct{ St *Store }

func (a *SnippetService) List() ([]Snippet, error)         { return a.St.ListSnippets() }
func (a *SnippetService) Save(sn Snippet) (Snippet, error) { return a.St.SaveSnippet(sn) }
func (a *SnippetService) Delete(id string) error           { return a.St.DeleteSnippet(id) }
