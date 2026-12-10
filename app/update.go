package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// version.txt is stamped from the release tag by .github/scripts/set-version.mjs.
//
//go:embed version.txt
var versionFile string

const (
	releaseRepo    = "RahalAmrith/Shellkeep"
	releasesAPI    = "https://api.github.com/repos/" + releaseRepo + "/releases/latest"
	releasesPrefix = "https://github.com/" + releaseRepo + "/releases"
)

func appVersion() string { return strings.TrimSpace(versionFile) }

// UpdateInfo is what the UI shows. It carries no user data and the check sends none.
type UpdateInfo struct {
	Current   string `json:"current"`
	Latest    string `json:"latest"`
	Available bool   `json:"available"`
	Notes     string `json:"notes"`
	URL       string `json:"url"`
	Published string `json:"published"`
}

type UpdateService struct {
	api    string
	client *http.Client
	cur    string
}

func NewUpdateService() *UpdateService {
	return &UpdateService{api: releasesAPI, client: &http.Client{Timeout: 10 * time.Second}, cur: appVersion()}
}

// Version returns the running app version.
func (u *UpdateService) Version() string { return u.cur }

// Check asks GitHub for the latest published (non-draft, non-prerelease) release. Only the
// repository name is sent; no host, vault or machine data.
func (u *UpdateService) Check() (UpdateInfo, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.api, nil)
	if err != nil {
		return UpdateInfo{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "Shellkeep/"+u.cur)
	resp, err := u.client.Do(req)
	if err != nil {
		return UpdateInfo{}, fmt.Errorf("could not reach GitHub: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return UpdateInfo{Current: u.cur}, nil // no release published yet
	}
	if resp.StatusCode != http.StatusOK {
		return UpdateInfo{}, fmt.Errorf("GitHub answered %s", resp.Status)
	}
	var rel struct {
		Tag       string `json:"tag_name"`
		Body      string `json:"body"`
		HTMLURL   string `json:"html_url"`
		Published string `json:"published_at"`
		Draft     bool   `json:"draft"`
		Pre       bool   `json:"prerelease"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&rel); err != nil {
		return UpdateInfo{}, err
	}
	info := UpdateInfo{Current: u.cur, Latest: strings.TrimPrefix(rel.Tag, "v"), Notes: rel.Body, URL: rel.HTMLURL, Published: rel.Published}
	if len(info.Notes) > 6000 {
		info.Notes = info.Notes[:6000] + "…"
	}
	if rel.Draft || rel.Pre || !isReleaseURL(rel.HTMLURL) {
		info.Latest, info.URL = "", ""
		return info, nil
	}
	info.Available = newerVersion(info.Latest, u.cur)
	return info, nil
}

// isReleaseURL reports whether url points at this repo's releases. GitHub normalizes a repo's
// owner/name casing in the URLs it returns, independent of how it was addressed in the request
// (e.g. "shellkeep" vs "Shellkeep"), so the comparison is ASCII case-insensitive.
func isReleaseURL(url string) bool {
	u := strings.ToLower(url)
	p := strings.ToLower(releasesPrefix)
	return u == p || strings.HasPrefix(u, p+"/")
}

// OpenReleasePage opens a release page in the system browser; only this repo's releases are allowed.
func (u *UpdateService) OpenReleasePage(url string) error {
	if !isReleaseURL(url) {
		return errors.New("refusing to open a URL outside the project's releases")
	}
	return application.Get().Browser.OpenURL(url)
}

var semverRe = regexp.MustCompile(`^v?(\d+)\.(\d+)\.(\d+)(?:-([0-9A-Za-z.-]+))?(?:\+[0-9A-Za-z.-]+)?$`)

// newerVersion reports whether a is strictly newer than b (semver 2.0 precedence). Unparseable → false.
func newerVersion(a, b string) bool {
	ma, mb := semverRe.FindStringSubmatch(a), semverRe.FindStringSubmatch(b)
	if ma == nil || mb == nil {
		return false
	}
	for i := 1; i <= 3; i++ {
		x, _ := strconv.Atoi(ma[i])
		y, _ := strconv.Atoi(mb[i])
		if x != y {
			return x > y
		}
	}
	pa, pb := ma[4], mb[4]
	switch {
	case pa == pb:
		return false
	case pa == "":
		return true // release beats pre-release
	case pb == "":
		return false
	}
	ia, ib := strings.Split(pa, "."), strings.Split(pb, ".")
	for i := 0; i < len(ia) && i < len(ib); i++ {
		na, ea := strconv.Atoi(ia[i])
		nb, eb := strconv.Atoi(ib[i])
		switch {
		case ea == nil && eb == nil && na != nb:
			return na > nb
		case ea == nil && eb != nil:
			return false // numeric < alphanumeric
		case ea != nil && eb == nil:
			return true
		case ea != nil && eb != nil && ia[i] != ib[i]:
			return ia[i] > ib[i]
		}
	}
	return len(ia) > len(ib)
}
