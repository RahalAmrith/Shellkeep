package main

import (
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// ---- ~/.ssh/config parser (SPEC §Import): Host, HostName, User, Port, IdentityFile, ProxyJump,
// ProxyCommand (only `ssh … -W %h:%p <jump>` wrappers). Anything else is reported, never guessed. ----

type sshBlock struct {
	patterns []string
	opts     [][2]string // lower-cased key, raw value (order preserved)
}

type sshCfgHost struct {
	Alias, HostName, User string
	Port                  int
	IdentityFile          string
	Jump                  []string // raw ProxyJump entries / alias names, in order
	JumpNone              bool
	Warnings              []string
}

// splitArgs splits an ssh_config value into words, honouring double quotes.
func splitArgs(s string) []string {
	var out []string
	var cur strings.Builder
	in, has := false, false
	for _, r := range s {
		switch {
		case r == '"':
			in, has = !in, true
		case (r == ' ' || r == '\t') && !in:
			if has || cur.Len() > 0 {
				out = append(out, cur.String())
				cur.Reset()
				has = false
			}
		default:
			cur.WriteRune(r)
		}
	}
	if has || cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

// parseSSHConfig returns the Host blocks plus notes about directives that are not supported.
func parseSSHConfig(text string) ([]sshBlock, []string) {
	var blocks []sshBlock
	var notes []string
	var cur *sshBlock
	skip := false // inside a Match block (not supported)
	for n, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		i := strings.IndexAny(line, " \t=")
		key, val := line, ""
		if i > 0 {
			key, val = line[:i], strings.TrimSpace(strings.TrimLeft(line[i:], " \t="))
		}
		key = strings.ToLower(key)
		switch key {
		case "host":
			blocks = append(blocks, sshBlock{patterns: splitArgs(val)})
			cur, skip = &blocks[len(blocks)-1], false
		case "match":
			skip, cur = true, nil
			notes = append(notes, fmt.Sprintf("line %d: “Match” blocks are not supported and were ignored", n+1))
		case "include":
			notes = append(notes, fmt.Sprintf("line %d: “Include %s” was not followed — import that file separately", n+1, val))
		default:
			if skip {
				continue
			}
			if cur == nil { // options before the first Host apply to everything
				blocks = append(blocks, sshBlock{patterns: []string{"*"}})
				cur = &blocks[len(blocks)-1]
			}
			cur.opts = append(cur.opts, [2]string{key, val})
		}
	}
	return blocks, notes
}

func globMatch(pat, s string) bool {
	var re strings.Builder
	re.WriteString("^")
	for _, r := range pat {
		switch r {
		case '*':
			re.WriteString(".*")
		case '?':
			re.WriteString(".")
		default:
			re.WriteString(regexp.QuoteMeta(string(r)))
		}
	}
	re.WriteString("$")
	ok, _ := regexp.MatchString(re.String(), s)
	return ok
}

func blockMatches(b sshBlock, alias string) bool {
	hit := false
	for _, p := range b.patterns {
		if strings.HasPrefix(p, "!") {
			if globMatch(p[1:], alias) {
				return false
			}
			continue
		}
		if globMatch(p, alias) {
			hit = true
		}
	}
	return hit
}

var proxyW = regexp.MustCompile(`(?i)\bssh\b.*?-W\s+%h:%p\s+(\S+)\s*$`)

// resolveSSHConfig expands every concrete (non-wildcard) alias with ssh's "first value wins" rule.
func resolveSSHConfig(blocks []sshBlock) []sshCfgHost {
	var aliases []string
	seen := map[string]bool{}
	for _, b := range blocks {
		for _, p := range b.patterns {
			if strings.ContainsAny(p, "*?!") || seen[p] {
				continue
			}
			seen[p] = true
			aliases = append(aliases, p)
		}
	}
	var out []sshCfgHost
	for _, a := range aliases {
		h := sshCfgHost{Alias: a}
		set := map[string]bool{}
		for _, b := range blocks {
			if !blockMatches(b, a) {
				continue
			}
			for _, o := range b.opts {
				k, v := o[0], o[1]
				if set[k] {
					continue
				}
				vals := splitArgs(v)
				if len(vals) == 0 {
					continue
				}
				switch k {
				case "hostname":
					h.HostName = strings.ReplaceAll(vals[0], "%h", a)
				case "user":
					h.User = vals[0]
				case "port":
					if p, err := strconv.Atoi(vals[0]); err == nil {
						h.Port = p
					} else {
						h.Warnings = append(h.Warnings, "invalid Port “"+vals[0]+"”")
					}
				case "identityfile":
					h.IdentityFile = expandHome(vals[0])
				case "proxyjump":
					if strings.EqualFold(vals[0], "none") {
						h.JumpNone = true
					} else {
						for _, j := range strings.Split(vals[0], ",") {
							if j = strings.TrimSpace(j); j != "" {
								h.Jump = append(h.Jump, j)
							}
						}
					}
				case "proxycommand":
					if m := proxyW.FindStringSubmatch(v); m != nil {
						h.Jump = []string{m[1]}
					} else if !strings.EqualFold(vals[0], "none") {
						h.Warnings = append(h.Warnings, "ProxyCommand “"+v+"” is not a plain `ssh -W %h:%p <jump>` wrapper — connect directly or set the jump chain by hand")
					}
				default:
					continue // unsupported options are silently irrelevant (ForwardAgent, etc.)
				}
				set[k] = true
			}
		}
		out = append(out, h)
	}
	return out
}

func expandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		if h, err := os.UserHomeDir(); err == nil {
			return filepath.Join(h, p[1:])
		}
	}
	return p
}

// parseJumpSpec parses "[user@]host[:port]".
func parseJumpSpec(s string) (user, host string, port int) {
	if i := strings.LastIndex(s, "@"); i >= 0 {
		user, s = s[:i], s[i+1:]
	}
	if i := strings.LastIndex(s, ":"); i > 0 && !strings.Contains(s[i+1:], "]") {
		if p, err := strconv.Atoi(s[i+1:]); err == nil {
			port, s = p, s[:i]
		}
	}
	return user, s, port
}

type SSHImportResult struct {
	Imported int      `json:"imported"`
	Skipped  []string `json:"skipped"` // already present
	Notes    []string `json:"notes"`   // things that could not be converted
}

// ImportSSHConfig reads an OpenSSH client config and creates hosts (with jump chains) for every concrete
// Host alias. Existing hosts (same label) are kept, never overwritten. IdentityFile → key auth by path.
func (h *HostService) ImportSSHConfig(path string) (SSHImportResult, error) {
	var res SSHImportResult
	if path == "" {
		return res, errors.New("choose a file first")
	}
	b, err := os.ReadFile(expandHome(path))
	if err != nil {
		return res, err
	}
	blocks, notes := parseSSHConfig(string(b))
	res.Notes = notes
	cfg := resolveSSHConfig(blocks)
	if len(cfg) == 0 {
		return res, errors.New("no concrete Host entries found in this file")
	}
	defUser := os.Getenv("USER")
	if u, err := user.Current(); err == nil && u.Username != "" {
		defUser = u.Username
	}
	existing, err := h.St.List()
	if err != nil {
		return res, err
	}
	byLabel := map[string]string{}
	for _, e := range existing {
		byLabel[strings.ToLower(e.Label)] = e.ID
	}
	ids := map[string]string{} // alias → host id
	type pending struct {
		id  string
		cfg sshCfgHost
	}
	var todo []pending
	for _, c := range cfg {
		for _, w := range c.Warnings {
			res.Notes = append(res.Notes, c.Alias+": "+w)
		}
		if id, ok := byLabel[strings.ToLower(c.Alias)]; ok {
			ids[c.Alias] = id
			res.Skipped = append(res.Skipped, c.Alias)
			continue
		}
		in := HostInput{HostDTO: HostDTO{Label: c.Alias, Addr: firstNonEmpty(c.HostName, c.Alias), Port: c.Port, User: firstNonEmpty(c.User, defUser), Auth: "agent", KeyPath: c.IdentityFile}}
		if c.IdentityFile != "" {
			in.Auth = "key"
		}
		if c.JumpNone || len(c.Jump) == 0 {
			in.JumpMode = "direct"
		}
		saved, err := h.St.Save(in)
		if err != nil {
			res.Notes = append(res.Notes, c.Alias+": "+err.Error())
			continue
		}
		ids[c.Alias] = saved.ID
		byLabel[strings.ToLower(c.Alias)] = saved.ID
		res.Imported++
		todo = append(todo, pending{saved.ID, c})
	}
	// second pass: jump chains (all aliases exist now); ad-hoc "user@host:port" hops become hosts.
	for _, p := range todo {
		if len(p.cfg.Jump) == 0 {
			continue
		}
		var chain []string
		ok := true
		for _, j := range p.cfg.Jump {
			if id, found := ids[j]; found {
				chain = append(chain, id)
				continue
			}
			u, host, port := parseJumpSpec(j)
			if id, found := ids[host]; found {
				chain = append(chain, id)
				continue
			}
			nh, err := h.St.Save(HostInput{HostDTO: HostDTO{Label: host, Addr: host, Port: port, User: firstNonEmpty(u, p.cfg.User, defUser), Auth: "agent", JumpMode: "direct"}})
			if err != nil {
				res.Notes = append(res.Notes, p.cfg.Alias+": jump hop “"+j+"”: "+err.Error())
				ok = false
				break
			}
			ids[host] = nh.ID
			res.Imported++
			chain = append(chain, nh.ID)
		}
		if !ok {
			continue
		}
		cur, err := h.St.Get(p.id)
		if err != nil {
			continue
		}
		cur.Jump, cur.JumpMode = chain, "custom"
		if _, err := h.St.Save(HostInput{HostDTO: cur}); err != nil {
			res.Notes = append(res.Notes, p.cfg.Alias+": jump chain not applied: "+err.Error())
		}
	}
	return res, nil
}

func firstNonEmpty(s ...string) string {
	for _, v := range s {
		if v != "" {
			return v
		}
	}
	return ""
}
