package pufferpanel

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"
)

// UpdateRepository is where this build looks for updates, it is replaced during a build
var UpdateRepository = "loumox85/pufferpanel-for-windows"

// updateTask is created by windows/update.ps1. It installs the latest release as SYSTEM, which the panel cannot do itself.
const updateTask = "PufferPanel update"

// updateCheckInterval keeps us far away from the rate limit of GitHub
const updateCheckInterval = time.Hour

// updateRefreshInterval does the same when somebody keeps asking for a new check
const updateRefreshInterval = 30 * time.Second

// UpdateChecker remembers the latest release for a while
type UpdateChecker struct {
	Url string

	locker  sync.Mutex
	checked time.Time
	latest  Release
}

type Release struct {
	Version string
	Url     string
}

var Updates = &UpdateChecker{}

// CanUpdate only builds which come from a release can be compared with one
func CanUpdate() bool {
	return runtime.GOOS == "windows" && strings.Contains(Version, "-win.")
}

// Latest gives the version of the latest release of this repository. With refresh, it does not rely on an earlier answer.
func (u *UpdateChecker) Latest(refresh bool) (Release, error) {
	u.locker.Lock()
	defer u.locker.Unlock()

	keep := updateCheckInterval
	if refresh {
		keep = updateRefreshInterval
	}
	if u.latest.Version != "" && time.Since(u.checked) < keep {
		return u.latest, nil
	}

	url := u.Url
	if url == "" {
		url = "https://api.github.com/repos/" + UpdateRepository + "/releases/latest"
	}
	client := http.Client{Timeout: 10 * time.Second}
	response, err := client.Get(url)
	if err != nil {
		return Release{}, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return Release{}, fmt.Errorf("cannot check for updates: %s", response.Status)
	}

	var data struct {
		TagName string `json:"tag_name"`
		HtmlUrl string `json:"html_url"`
	}
	if err = json.NewDecoder(response.Body).Decode(&data); err != nil {
		return Release{}, err
	}

	u.latest = Release{Version: strings.TrimPrefix(data.TagName, "win-"), Url: data.HtmlUrl}
	u.checked = time.Now()
	return u.latest, nil
}

// StartUpdate asks for the installation of the latest release. The panel stops while it runs.
func StartUpdate() error {
	output, err := exec.Command("schtasks", "/run", "/tn", updateTask).CombinedOutput()
	if err != nil {
		return fmt.Errorf("cannot start the update: %w: %s", err, strings.TrimSpace(string(output)))
	}
	return nil
}
