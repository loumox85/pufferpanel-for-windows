package api

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/pufferpanel/pufferpanel/v3"
	"github.com/pufferpanel/pufferpanel/v3/middleware"
	"github.com/pufferpanel/pufferpanel/v3/response"
	"github.com/pufferpanel/pufferpanel/v3/scopes"
	"github.com/pufferpanel/pufferpanel/v3/servers"
	"github.com/pufferpanel/pufferpanel/v3/utils"
)

func registerUpdate(g *gin.RouterGroup) {
	g.Handle("GET", "", middleware.RequiresPermission(scopes.ScopeSettingsEdit), getUpdate)
	g.Handle("POST", "", middleware.RequiresPermission(scopes.ScopeSettingsEdit), startUpdate)
	g.Handle("OPTIONS", "", response.CreateOptions("GET", "POST"))
}

type UpdateStatus struct {
	Current   string          `json:"current"`
	Latest    string          `json:"latest,omitempty"`
	Url       string          `json:"url,omitempty"`
	Available bool            `json:"available"`
	Running   []RunningServer `json:"running"`
} //@name UpdateStatus

type RunningServer struct {
	Name      string `json:"name"`
	AutoStart bool   `json:"autoStart"`
} //@name RunningServer

// @Summary Get update
// @Description Tells if a newer version of the panel exists, and which servers an update would stop
// @Success 200 {object} UpdateStatus
// @Param refresh query bool false "Check again now"
// @Router /api/update [get]
// @Security OAuth2Application[settings.edit]
func getUpdate(c *gin.Context) {
	status := UpdateStatus{Current: pufferpanel.Version, Running: make([]RunningServer, 0)}

	for _, server := range servers.GetAll() {
		if running, err := server.IsRunning(); err == nil && running {
			status.Running = append(status.Running, RunningServer{Name: server.Display, AutoStart: server.IsAutoStart()})
		}
	}

	if pufferpanel.CanUpdate() {
		latest, err := pufferpanel.Updates.Latest(utils.GetQueryBool(c, "refresh"))
		if response.HandleError(c, err, http.StatusBadGateway) {
			return
		}
		status.Latest = latest.Version
		status.Url = latest.Url
		status.Available = latest.Version != pufferpanel.Version
	}

	c.JSON(http.StatusOK, status)
}

// @Summary Update the panel
// @Description Installs the latest version, which stops the panel and its servers for a moment
// @Success 202 {object} nil
// @Router /api/update [post]
// @Security OAuth2Application[settings.edit]
func startUpdate(c *gin.Context) {
	if !pufferpanel.CanUpdate() {
		c.Status(http.StatusNotFound)
		return
	}

	for _, server := range servers.GetAll() {
		if server.IsBackingUp() || server.IsRestoring() || server.GetEnvironment().IsInstalling() {
			response.HandleError(c, pufferpanel.ErrBackupInProgress, http.StatusConflict)
			return
		}
	}

	if response.HandleError(c, pufferpanel.StartUpdate(), http.StatusInternalServerError) {
		return
	}
	c.Status(http.StatusAccepted)
}
