package handlers

import (
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/invopop/ctxi18n/i18n"
	"github.com/labstack/echo/v4"
	openuem_nats "github.com/open-uem/nats"
	"github.com/open-uem/openuem-console/internal/views/filters"
	"github.com/open-uem/openuem-console/internal/views/partials"
	"github.com/open-uem/openuem-console/internal/views/security_views"
)

func (h *Handler) ListAntivirusStatus(c echo.Context) error {
	var err error

	commonInfo, err := h.GetCommonInfo(c)
	if err != nil {
		return err
	}

	itemsPerPage, err := h.Model.GetDefaultItemsPerPage()
	if err != nil {
		log.Println("[ERROR]: could not get items per page from database")
		itemsPerPage = 5
	}

	p := partials.NewPaginationAndSort(itemsPerPage)
	p.GetPaginationAndSortParams(c.FormValue("page"), c.FormValue("pageSize"), c.FormValue("sortBy"), c.FormValue("sortOrder"), c.FormValue("currentSortBy"), itemsPerPage)

	// Get filters values
	f, err := h.GetEDRFilters(c)
	if err != nil {
		return RenderError(c, partials.ErrorMessage(err.Error(), false))
	}

	antiviri, err := h.Model.GetAntiviriByPage(p, *f, commonInfo)
	if err != nil {
		return RenderError(c, partials.ErrorMessage(err.Error(), false))
	}

	p.NItems, err = h.Model.CountAllAntiviri(*f, commonInfo)
	if err != nil {
		return RenderError(c, partials.ErrorMessage(err.Error(), false))
	}

	refreshTime, err := h.Model.GetDefaultRefreshTime()
	if err != nil {
		log.Println("[ERROR]: could not get refresh time from database")
		refreshTime = 5
	}

	// get options
	options := security_views.FilterOptions{}

	options.AvailableOSes, err = h.Model.GetAgentsUsedOSes(commonInfo, *f, true)
	if err != nil {
		return RenderError(c, partials.ErrorMessage(err.Error(), false))
	}

	options.AvailableEDRNames, err = h.Model.GetEDRNamesOptions(commonInfo, f)
	if err != nil {
		return RenderError(c, partials.ErrorMessage(err.Error(), false))
	}

	options.AvailableEDREnabledStatus, err = h.Model.GetEDREnabledStatusOptions(commonInfo, f)
	if err != nil {
		return RenderError(c, partials.ErrorMessage(err.Error(), false))
	}

	options.AvailableEDRUpdatedStatus, err = h.Model.GetEDRUpdateStatusOptions(commonInfo, f)
	if err != nil {
		return RenderError(c, partials.ErrorMessage(err.Error(), false))
	}

	return RenderView(c, security_views.SecurityIndex("| Security", security_views.EDR(c, p, *f, antiviri, &options, refreshTime, itemsPerPage, commonInfo), commonInfo))
}

func (h *Handler) ListSecurityUpdatesStatus(c echo.Context) error {
	var err error

	commonInfo, err := h.GetCommonInfo(c)
	if err != nil {
		return err
	}

	itemsPerPage, err := h.Model.GetDefaultItemsPerPage()
	if err != nil {
		log.Println("[ERROR]: could not get items per page from database")
		itemsPerPage = 5
	}

	p := partials.NewPaginationAndSort(itemsPerPage)
	p.GetPaginationAndSortParams(c.FormValue("page"), c.FormValue("pageSize"), c.FormValue("sortBy"), c.FormValue("sortOrder"), c.FormValue("currentSortBy"), itemsPerPage)

	// Get filters values
	f, availableOSes, availableUpdateStatus, err := h.GetSystemUpdatesFilters(c)
	if err != nil {
		return RenderError(c, partials.ErrorMessage(err.Error(), false))
	}

	systemUpdates, err := h.Model.GetSystemUpdatesByPage(p, *f, commonInfo)
	if err != nil {
		return RenderError(c, partials.ErrorMessage(err.Error(), false))
	}

	p.NItems, err = h.Model.CountAllSystemUpdates(*f, commonInfo)
	if err != nil {
		return RenderError(c, partials.ErrorMessage(err.Error(), false))
	}

	refreshTime, err := h.Model.GetDefaultRefreshTime()
	if err != nil {
		log.Println("[ERROR]: could not get refresh time from database")
		refreshTime = 5
	}

	return RenderView(c, security_views.SecurityIndex("| Security", security_views.SecurityUpdates(c, p, *f, systemUpdates, availableOSes, availableUpdateStatus, refreshTime, itemsPerPage, commonInfo), commonInfo))
}

func (h *Handler) ListLatestUpdates(c echo.Context) error {
	var err error

	commonInfo, err := h.GetCommonInfo(c)
	if err != nil {
		return err
	}

	agentId := c.Param("uuid")
	if agentId == "" {
		return RenderError(c, partials.ErrorMessage(i18n.T(c.Request().Context(), "agents.no_empty_id"), false))
	}

	agent, err := h.Model.GetAgentById(agentId, commonInfo)
	if err != nil {
		return RenderError(c, partials.ErrorMessage(i18n.T(c.Request().Context(), "agents.could_not_get_agent"), false))
	}

	itemsPerPage, err := h.Model.GetDefaultItemsPerPage()
	if err != nil {
		log.Println("[ERROR]: could not get items per page from database")
		itemsPerPage = 5
	}

	p := partials.NewPaginationAndSort(itemsPerPage)
	p.GetPaginationAndSortParams(c.FormValue("page"), c.FormValue("pageSize"), c.FormValue("sortBy"), c.FormValue("sortOrder"), c.FormValue("currentSortBy"), itemsPerPage)

	if p.SortBy == "" {
		p.SortBy = "name"
		p.SortOrder = "asc"
	}

	p.NItems, err = h.Model.CountLatestUpdates(agentId, commonInfo)
	if err != nil {
		return RenderError(c, partials.ErrorMessage(err.Error(), false))
	}

	updates, err := h.Model.GetLatestUpdates(agentId, p, commonInfo)
	if err != nil {
		return RenderView(c, security_views.SecurityIndex("| Security", partials.Error(c, err.Error(), "Security", partials.GetNavigationUrl(commonInfo, "/security"), commonInfo), commonInfo))
	}

	pendingUpdates, err := h.Model.GetPendingUpdates(agentId, commonInfo)
	if err != nil {
		return RenderView(c, security_views.SecurityIndex("| Security", partials.Error(c, err.Error(), "Security", partials.GetNavigationUrl(commonInfo, "/security"), commonInfo), commonInfo))
	}

	installs, err := h.Model.GetWindowsUpdateInstalls(agentId, commonInfo)
	if err != nil {
		return RenderView(c, security_views.SecurityIndex("| Security", partials.Error(c, err.Error(), "Security", partials.GetNavigationUrl(commonInfo, "/security"), commonInfo), commonInfo))
	}

	rebootRequired, err := h.Model.IsRebootRequiredForAgent(agentId)
	if err != nil {
		log.Println("[ERROR]: could not get reboot required status from database")
		rebootRequired = false
	}

	if c.Request().Method == "POST" {
		return RenderView(c, security_views.LatestUpdates(c, p, agent, updates, pendingUpdates, installs, rebootRequired, itemsPerPage, commonInfo))
	}

	return RenderView(c, security_views.SecurityIndex("| Security", security_views.LatestUpdates(c, p, agent, updates, pendingUpdates, installs, rebootRequired, itemsPerPage, commonInfo), commonInfo))
}

func (h *Handler) GetEDRFilters(c echo.Context) (*filters.AgentFilter, error) {
	// Get filters values
	f := filters.AgentFilter{}

	commonInfo, err := h.GetCommonInfo(c)
	if err != nil {
		return nil, err
	}

	// Get the filters
	f.Nickname = c.FormValue("filterByNickname")
	f.Search = c.FormValue("filterBySearch")

	availableOSes, err := h.Model.GetAgentsUsedOSes(commonInfo, f, true)
	if err != nil {
		return nil, err
	}
	filteredAgentOSes := []string{}
	for index := range availableOSes {
		value := c.FormValue(fmt.Sprintf("filterByAgentOS%d", index))
		if value != "" {
			filteredAgentOSes = append(filteredAgentOSes, value)
		}
	}
	f.AgentOSVersions = filteredAgentOSes

	detectedAntiviri, err := h.Model.GetDetectedAntiviri(commonInfo, f)
	if err != nil {
		return nil, err
	}
	filteredAntiviri := []string{}
	for index := range detectedAntiviri {
		value := c.FormValue(fmt.Sprintf("filterByAntivirusName%d", index))
		if value != "" {
			filteredAntiviri = append(filteredAntiviri, value)
		}
	}
	f.AntivirusNameOptions = filteredAntiviri

	filteredEnableStatus := []string{}
	for index := range []string{"Enabled", "Disabled"} {
		value := c.FormValue(fmt.Sprintf("filterByAntivirusEnabled%d", index))
		if value != "" {
			filteredEnableStatus = append(filteredEnableStatus, value)
		}
	}
	f.AntivirusEnabledOptions = filteredEnableStatus

	filteredUpdateStatus := []string{}
	for index := range []string{"UpdatedYes", "UpdatedNo"} {
		value := c.FormValue(fmt.Sprintf("filterByAntivirusUpdated%d", index))
		if value != "" {
			filteredUpdateStatus = append(filteredUpdateStatus, value)
		}
	}
	f.AntivirusUpdatedOptions = filteredUpdateStatus

	return &f, nil
}

func (h *Handler) GetSystemUpdatesFilters(c echo.Context) (*filters.AgentFilter, []string, []string, error) {
	// Get filters values
	f := filters.AgentFilter{}

	commonInfo, err := h.GetCommonInfo(c)
	if err != nil {
		return nil, nil, nil, err
	}

	f.Nickname = c.FormValue("filterByNickname")

	availableOSes, err := h.Model.GetAgentsUsedOSes(commonInfo, f, false)
	if err != nil {
		return nil, nil, nil, err
	}
	filteredAgentOSes := []string{}
	for index := range availableOSes {
		value := c.FormValue(fmt.Sprintf("filterByAgentOS%d", index))
		if value != "" {
			filteredAgentOSes = append(filteredAgentOSes, value)
		}
	}
	f.AgentOSVersions = filteredAgentOSes

	lastSearchFrom := c.FormValue("filterByLastSearchDateFrom")
	if lastSearchFrom != "" {
		f.LastSearchFrom = lastSearchFrom
	}
	lastSearchTo := c.FormValue("filterByLastSearchDateTo")
	if lastSearchTo != "" {
		f.LastSearchTo = lastSearchTo
	}

	lastInstallFrom := c.FormValue("filterByLastInstallDateFrom")
	if lastInstallFrom != "" {
		f.LastInstallFrom = lastInstallFrom
	}
	lastInstallTo := c.FormValue("filterByLastInstallDateTo")
	if lastInstallTo != "" {
		f.LastInstallTo = lastInstallTo
	}

	filteredPendingUpdates := []string{}
	for index := range []string{"Yes", "No"} {
		value := c.FormValue(fmt.Sprintf("filterByPendingUpdate%d", index))
		if value != "" {
			filteredPendingUpdates = append(filteredPendingUpdates, value)
		}
	}
	f.PendingUpdateOptions = filteredPendingUpdates

	availableUpdateStatus := openuem_nats.SystemUpdatePossibleStatus()
	filteredUpdateStatus := []string{}
	for index := range availableUpdateStatus {
		value := c.FormValue(fmt.Sprintf("filterByUpdateStatus%d", index))
		if value != "" {
			filteredUpdateStatus = append(filteredUpdateStatus, value)
		}
	}
	f.UpdateStatus = filteredUpdateStatus

	return &f, availableOSes, availableUpdateStatus, err
}

// WUScanUpdates asks the agent to run an online Windows Update scan and report back
func (h *Handler) WUScanUpdates(c echo.Context) error {
	agentId := c.Param("uuid")
	if agentId == "" {
		return RenderError(c, partials.ErrorMessage(i18n.T(c.Request().Context(), "agents.no_empty_id"), false))
	}

	if h.NATSConnection == nil || !h.NATSConnection.IsConnected() {
		return RenderError(c, partials.ErrorMessage(i18n.T(c.Request().Context(), "nats.not_connected"), false))
	}

	if _, err := h.NATSConnection.Request("agent.wu_scan."+agentId, nil, time.Duration(h.NATSTimeout)*time.Second); err != nil {
		return RenderError(c, partials.ErrorMessage(i18n.T(c.Request().Context(), "nats.request_error", err.Error()), true))
	}

	return RenderSuccess(c, partials.SuccessMessage(i18n.T(c.Request().Context(), "pending_updates.scan_started")))
}

// WUInstallUpdates asks the agent to download and install the selected Windows updates
func (h *Handler) WUInstallUpdates(c echo.Context) error {
	agentId := c.Param("uuid")
	if agentId == "" {
		return RenderError(c, partials.ErrorMessage(i18n.T(c.Request().Context(), "agents.no_empty_id"), false))
	}

	if h.NATSConnection == nil || !h.NATSConnection.IsConnected() {
		return RenderError(c, partials.ErrorMessage(i18n.T(c.Request().Context(), "nats.not_connected"), false))
	}

	action := openuem_nats.WindowsUpdateInstallAction{
		AgentID: agentId,
		When:    time.Now(),
	}

	if c.FormValue("installAll") == "" {
		if err := c.Request().ParseForm(); err != nil {
			return RenderError(c, partials.ErrorMessage(i18n.T(c.Request().Context(), "pending_updates.install_could_not_parse"), false))
		}
		action.UpdateIDs = c.Request().Form["updateIds"]
		if len(action.UpdateIDs) == 0 {
			return RenderError(c, partials.ErrorMessage(i18n.T(c.Request().Context(), "pending_updates.install_no_selection"), false))
		}
	}

	data, err := json.Marshal(action)
	if err != nil {
		log.Printf("[ERROR]: could not marshall the Windows Update install request, reason: %v\n", err)
		return RenderError(c, partials.ErrorMessage(i18n.T(c.Request().Context(), "pending_updates.install_could_not_marshal"), false))
	}

	response, err := h.NATSConnection.Request("agent.wu_install."+agentId, data, time.Duration(h.NATSTimeout)*time.Second)
	if err != nil {
		return RenderError(c, partials.ErrorMessage(i18n.T(c.Request().Context(), "nats.request_error", err.Error()), true))
	}

	if strings.HasPrefix(string(response.Data), "error") {
		return RenderError(c, partials.ErrorMessage(i18n.T(c.Request().Context(), "pending_updates.install_agent_error", string(response.Data)), false))
	}

	return RenderSuccess(c, partials.SuccessMessage(i18n.T(c.Request().Context(), "pending_updates.install_started")))
}
