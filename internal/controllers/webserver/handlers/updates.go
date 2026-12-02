package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/invopop/ctxi18n/i18n"
	"github.com/labstack/echo/v4"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/open-uem/ent"
	"github.com/open-uem/ent/agent"
	openuem_nats "github.com/open-uem/nats"
	"github.com/open-uem/openuem-console/internal/models"
	"github.com/open-uem/openuem-console/internal/views/computers_views"
	"github.com/open-uem/openuem-console/internal/views/deploy_views"
	"github.com/open-uem/openuem-console/internal/views/filters"
	"github.com/open-uem/openuem-console/internal/views/partials"
)

const (
	// Listing updates can take a while: winget runs as SYSTEM and in every user session
	listPackageUpdatesTimeout = 10 * time.Minute
	// Agents answer as soon as an update run starts
	updatePackagesTimeout = 10 * time.Second
	// Maximum number of agents asked to update packages at the same time
	updatePackagesConcurrency = 16
	// Agents answer status requests without running the package manager
	updateStatusTimeout = 5 * time.Second
	agentPingTimeout    = 2 * time.Second

	// Subject of the update requests queued in AGENTS_STREAM (agent.update.>)
	queuedUpdatePackagesSubject = "agent.update.packages."
)

// DeployUpdate shows the page to update a package on several agents
func (h *Handler) DeployUpdate(c echo.Context) error {
	return h.DeployAction(c, deploy_views.ActionUpdate)
}

// DeployUpdateAll shows the agents where every package with an available update can be updated
func (h *Handler) DeployUpdateAll(c echo.Context) error {
	return h.SelectAgentsForDeployment(c, deploy_views.ActionUpdateAll)
}

// UpdateAllPackagesOnAgents queues an update run for every agent. The requests are kept in
// the agents' JetStream stream, so agents that are offline start the run when they connect.
func (h *Handler) UpdateAllPackagesOnAgents(c echo.Context, agentIDs []string, commonInfo *partials.CommonInfo) error {
	if h.JetStream == nil || h.NATSConnection == nil || !h.NATSConnection.IsConnected() {
		return RenderError(c, partials.ErrorMessage(i18n.T(c.Request().Context(), "nats.not_connected"), false))
	}

	// Only agents of the current organization and site can be asked
	nicknames := map[string]string{}
	allowed := []string{}
	for _, agentID := range agentIDs {
		agent, err := h.Model.GetAgentById(agentID, commonInfo)
		if err != nil {
			continue
		}
		nicknames[agentID] = agent.Nickname
		allowed = append(allowed, agentID)
	}
	if len(allowed) == 0 {
		return RenderError(c, partials.ErrorMessage(i18n.T(c.Request().Context(), "agents.no_selected_agents_to_deploy"), true))
	}

	result := deploy_views.UpdateAllResult{}
	for agentID, outcome := range h.queuePackageUpdates(allowed) {
		switch {
		case errors.Is(outcome.err, errUpdateNotQueued):
			result.Failures = append(result.Failures, deploy_views.UpdateRequestFailure{Computer: nicknames[agentID], Reason: i18n.T(c.Request().Context(), "updateall.not_queued")})
		case outcome.err != nil:
			result.Failures = append(result.Failures, deploy_views.UpdateRequestFailure{Computer: nicknames[agentID], Reason: outcome.err.Error()})
		case outcome.online:
			result.Started++
		default:
			result.Queued = append(result.Queued, nicknames[agentID])
		}
	}
	slices.Sort(result.Queued)

	return RenderView(c, deploy_views.DeployIndex("| Deploy", deploy_views.UpdateAllRequested(c, result, commonInfo), commonInfo))
}

type queueOutcome struct {
	online bool
	err    error
}

// errUpdateNotQueued is returned when an offline agent can't receive queued requests, e.g.
// its version doesn't support it: AGENTS_STREAM only keeps messages agents are interested in
var errUpdateNotQueued = errors.New("the update request could not be queued")

// queuePackageUpdates publishes, concurrently, an update request for every agent in
// AGENTS_STREAM and checks which agents are online and start the run right away
func (h *Handler) queuePackageUpdates(agentIDs []string) map[string]queueOutcome {
	var mu sync.Mutex
	var wg sync.WaitGroup
	outcomes := map[string]queueOutcome{}
	limit := make(chan struct{}, updatePackagesConcurrency)

	for _, agentID := range agentIDs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			limit <- struct{}{}
			defer func() { <-limit }()

			outcome := queueOutcome{}
			// A request still waiting for an offline agent covers this one: each request
			// would be a run of its own when the agent connects
			if queued, known := h.queuedPackageUpdates(agentID); known && queued {
				outcome.online = h.agentIsOnline(agentID)
			} else if outcome.err = h.queueAgentPackageUpdates(agentID); outcome.err == nil {
				outcome.online = h.agentIsOnline(agentID)
				if queued, known := h.queuedPackageUpdates(agentID); !outcome.online && known && !queued {
					outcome.err = errUpdateNotQueued
				}
			}

			mu.Lock()
			outcomes[agentID] = outcome
			mu.Unlock()
		}()
	}
	wg.Wait()

	return outcomes
}

func (h *Handler) queueAgentPackageUpdates(agentID string) error {
	data, err := json.Marshal(openuem_nats.UpdatePackagesRequest{AgentId: agentID, RequestedAt: time.Now()})
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), updatePackagesTimeout)
	defer cancel()

	_, err = h.JetStream.Publish(ctx, queuedUpdatePackagesSubject+agentID, data)
	return err
}

func (h *Handler) agentIsOnline(agentID string) bool {
	_, err := h.NATSConnection.Request("agent.ping."+agentID, nil, agentPingTimeout)
	return err == nil
}

// queuedPackageUpdates reports if an update request is waiting in AGENTS_STREAM for an
// agent. Messages are removed from the stream once the agent has received them. known is
// false if the stream couldn't be read, e.g. because NATS doesn't allow it.
func (h *Handler) queuedPackageUpdates(agentID string) (queued bool, known bool) {
	if h.AgentStream == nil {
		return false, false
	}

	ctx, cancel := context.WithTimeout(context.Background(), agentPingTimeout)
	defer cancel()

	_, err := h.AgentStream.GetLastMsgForSubject(ctx, queuedUpdatePackagesSubject+agentID)
	switch {
	case err == nil:
		return true, true
	case errors.Is(err, jetstream.ErrMsgNotFound):
		return false, true
	default:
		return false, false
	}
}

// DeployUpdateStatus shows the status of the software update runs of the agents
func (h *Handler) DeployUpdateStatus(c echo.Context) error {
	commonInfo, err := h.GetCommonInfo(c)
	if err != nil {
		return err
	}

	if h.NATSConnection == nil || !h.NATSConnection.IsConnected() {
		return RenderError(c, partials.ErrorMessage(i18n.T(c.Request().Context(), "nats.not_connected"), false))
	}

	itemsPerPage, err := h.Model.GetDefaultItemsPerPage()
	if err != nil {
		log.Println("[ERROR]: could not get items per page from database")
		itemsPerPage = 5
	}

	p := partials.NewPaginationAndSort(itemsPerPage)
	p.GetPaginationAndSortParams(c.FormValue("page"), c.FormValue("pageSize"), c.FormValue("sortBy"), c.FormValue("sortOrder"), c.FormValue("currentSortBy"), itemsPerPage)
	if p.SortBy == "" {
		p.SortBy = "nickname"
		p.SortOrder = "asc"
	}

	f, availableOSes, err := h.GetSoftwareUpdateStatusFilters(c)
	if err != nil {
		return RenderError(c, partials.ErrorMessage(err.Error(), true))
	}

	// The status of the last update run is asked live, so the status filter, the sorting
	// by status or last run and the pagination happen in memory, after the answers
	agents, err := h.Model.GetAllUpdateStatusAgents(f, commonInfo)
	if err != nil {
		return RenderError(c, partials.ErrorMessage(err.Error(), true))
	}

	rows := h.updateStatuses(agents)

	if len(f.Statuses) > 0 {
		filtered := []deploy_views.UpdateStatusRow{}
		for _, row := range rows {
			if slices.Contains(f.Statuses, row.Status()) {
				filtered = append(filtered, row)
			}
		}
		rows = filtered
	}

	sortUpdateStatusRows(rows, p)

	p.NItems = len(rows)
	rows = pageOfUpdateStatusRows(rows, p)

	refreshTime, err := h.Model.GetDefaultRefreshTime()
	if err != nil {
		log.Println("[ERROR]: could not get refresh time from database")
		refreshTime = 5
	}

	return RenderView(c, deploy_views.DeployIndex("| Deploy", deploy_views.UpdateStatus(c, p, f, availableOSes, rows, refreshTime, itemsPerPage, commonInfo), commonInfo))
}

// GetSoftwareUpdateStatusFilters reads the filters of the update status page from the
// request and returns them together with the OSes of the computers of the scope
func (h *Handler) GetSoftwareUpdateStatusFilters(c echo.Context) (filters.SoftwareUpdateStatusFilter, []string, error) {
	f := filters.SoftwareUpdateStatusFilter{}

	commonInfo, err := h.GetCommonInfo(c)
	if err != nil {
		return f, nil, err
	}

	f.Nickname = c.FormValue("filterByNickname")

	// The available OSes are also the filter options, so the filtered OSes are read by
	// index like the other pages do
	availableOSes, err := h.Model.GetAgentsUsedOSes(commonInfo, filters.AgentFilter{Nickname: f.Nickname}, false)
	if err != nil {
		return f, nil, err
	}
	for index := range availableOSes {
		value := c.FormValue(fmt.Sprintf("filterByAgentOS%d", index))
		if value != "" {
			f.OSVersions = append(f.OSVersions, value)
		}
	}

	options := deploy_views.UpdateRunStatusOptions()
	for index := range options {
		value := c.FormValue(fmt.Sprintf("filterByStatus%d", index))
		if value != "" && slices.Contains(options, value) {
			f.Statuses = append(f.Statuses, value)
		}
	}

	return f, availableOSes, nil
}

// updateStatusOrder sorts the statuses by the attention they need: the runs in progress
// first, then the failures, and the runs that finished without failures last
var updateStatusOrder = map[string]int{
	deploy_views.UpdateRunStatusRunning:     0,
	deploy_views.UpdateRunStatusFailed:      1,
	deploy_views.UpdateRunStatusRequested:   2,
	deploy_views.UpdateRunStatusQueued:      3,
	deploy_views.UpdateRunStatusNever:       4,
	deploy_views.UpdateRunStatusOffline:     5,
	deploy_views.UpdateRunStatusUnsupported: 6,
	deploy_views.UpdateRunStatusFinished:    7,
}

// sortUpdateStatusRows sorts the rows of the update status page in memory, because the
// status and the time of the last run only exist once the agents have answered
func sortUpdateStatusRows(rows []deploy_views.UpdateStatusRow, p partials.PaginationAndSort) {
	statusOrder := func(row deploy_views.UpdateStatusRow) int {
		if order, ok := updateStatusOrder[row.Status()]; ok {
			return order
		}
		return len(updateStatusOrder)
	}
	lastRun := func(row deploy_views.UpdateStatusRow) time.Time {
		if row.Run != nil {
			return row.Run.Started
		}
		return time.Time{}
	}

	slices.SortStableFunc(rows, func(a, b deploy_views.UpdateStatusRow) int {
		cmp := 0
		switch p.SortBy {
		case "os":
			cmp = strings.Compare(a.OS, b.OS)
		case "status":
			cmp = statusOrder(a) - statusOrder(b)
		case "lastrun":
			cmp = lastRun(a).Compare(lastRun(b))
		default:
			cmp = strings.Compare(a.Nickname, b.Nickname)
		}
		if p.SortOrder == "desc" {
			cmp = -cmp
		}
		// The nickname breaks the ties, so that the order of a page is stable
		if cmp == 0 {
			cmp = strings.Compare(a.Nickname, b.Nickname)
		}
		return cmp
	})
}

// pageOfUpdateStatusRows returns the rows of the current page, the pagination of the
// update statuses happens in memory
func pageOfUpdateStatusRows(rows []deploy_views.UpdateStatusRow, p partials.PaginationAndSort) []deploy_views.UpdateStatusRow {
	if p.PageSize <= 0 {
		return rows
	}
	first := (p.CurrentPage - 1) * p.PageSize
	if first < 0 || first >= len(rows) {
		return []deploy_views.UpdateStatusRow{}
	}
	last := first + p.PageSize
	if last > len(rows) {
		last = len(rows)
	}
	return rows[first:last]
}

// updateStatuses asks the agents, concurrently, for the status of their last update run
func (h *Handler) updateStatuses(agents []*ent.Agent) []deploy_views.UpdateStatusRow {
	var wg sync.WaitGroup
	rows := make([]deploy_views.UpdateStatusRow, len(agents))
	limit := make(chan struct{}, updatePackagesConcurrency)
	request, _ := json.Marshal(openuem_nats.ListPackageUpdatesRequest{StatusOnly: true})

	for i, agent := range agents {
		wg.Add(1)
		go func() {
			defer wg.Done()
			limit <- struct{}{}
			defer func() { <-limit }()

			row := deploy_views.UpdateStatusRow{AgentID: agent.ID, Nickname: agent.Nickname, OS: agent.Os}

			msg, err := h.NATSConnection.Request("agent.listpackageupdates."+agent.ID, request, updateStatusTimeout)
			if err == nil {
				response := openuem_nats.AvailableUpdatesResponse{}
				if err := json.Unmarshal(msg.Data, &response); err == nil {
					row.Reachable = true
					row.Run = response.LastRun
				}
			} else {
				// Agents that don't support software updates are online but don't answer
				row.Online = h.agentIsOnline(agent.ID)
			}
			row.Queued, _ = h.queuedPackageUpdates(agent.ID)

			rows[i] = row
		}()
	}
	wg.Wait()

	return rows
}

// updateRunStatuses asks the agents, concurrently, for the status of their last update
// run, like updateStatuses does, and classifies them for the dashboard's pie chart. It
// returns the classification and the number of agents that were asked, agents waiting
// for admission are not counted
func (h *Handler) updateRunStatuses(agents []*ent.Agent) (models.UpdateRunStatusCounts, int) {
	counts := models.UpdateRunStatusCounts{}

	request, err := json.Marshal(openuem_nats.ListPackageUpdatesRequest{StatusOnly: true})
	if err != nil {
		return counts, 0
	}

	ids := []string{}
	for _, a := range agents {
		if a.AgentStatus != agent.AgentStatusWaitingForAdmission {
			ids = append(ids, a.ID)
		}
	}

	var wg sync.WaitGroup
	var mu sync.Mutex
	limit := make(chan struct{}, updatePackagesConcurrency)

	for _, agentID := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			limit <- struct{}{}
			defer func() { <-limit }()

			msg, err := h.NATSConnection.Request("agent.listpackageupdates."+agentID, request, updateStatusTimeout)
			if err != nil {
				mu.Lock()
				counts.Unreachable++
				mu.Unlock()
				return
			}

			response := openuem_nats.AvailableUpdatesResponse{}
			if err := json.Unmarshal(msg.Data, &response); err != nil {
				mu.Lock()
				counts.Unreachable++
				mu.Unlock()
				return
			}

			mu.Lock()
			defer mu.Unlock()
			switch {
			case response.LastRun == nil:
				counts.Never++
			case response.LastRun.Running():
				counts.Running++
			case response.LastRun.Error != "":
				counts.Failed++
			default:
				_, _, failed := response.LastRun.Counts()
				if failed > 0 {
					counts.Failed++
				} else {
					counts.Finished++
				}
			}
		}()
	}
	wg.Wait()

	return counts, len(ids)
}

// errAgentUpdateRefused is returned when the agent refuses to start an update run
type errAgentUpdateRefused struct{ reason string }

func (e errAgentUpdateRefused) Error() string { return e.reason }

func (h *Handler) requestAgentPackageUpdates(agentID string, packages []openuem_nats.AvailableUpdate) error {
	data, err := json.Marshal(openuem_nats.UpdatePackagesRequest{AgentId: agentID, Packages: packages})
	if err != nil {
		return err
	}

	msg, err := h.NATSConnection.Request("agent.updatepackages."+agentID, data, updatePackagesTimeout)
	if err != nil {
		return err
	}

	if len(msg.Data) > 0 {
		return errAgentUpdateRefused{reason: string(msg.Data)}
	}
	return nil
}

func updateRequestErrorMessage(c echo.Context, err error) string {
	var refused errAgentUpdateRefused
	switch {
	case errors.Is(err, nats.ErrNoResponders):
		return i18n.T(c.Request().Context(), "package_updates.agent_not_reachable")
	case errors.Is(err, nats.ErrTimeout):
		return i18n.T(c.Request().Context(), "package_updates.agent_timeout")
	case errors.As(err, &refused):
		return refused.reason
	default:
		return err.Error()
	}
}

// ComputerUpdates shows the page where the available updates of a computer are listed
func (h *Handler) ComputerUpdates(c echo.Context) error {
	commonInfo, err := h.GetCommonInfo(c)
	if err != nil {
		return err
	}

	agentID := c.Param("uuid")
	if agentID == "" {
		return RenderError(c, partials.ErrorMessage(i18n.T(c.Request().Context(), "agents.no_empty_id"), false))
	}

	agent, err := h.Model.GetAgentById(agentID, commonInfo)
	if err != nil {
		return RenderView(c, computers_views.InventoryIndex(" | Inventory", partials.Error(c, err.Error(), "Computers", partials.GetNavigationUrl(commonInfo, "/computers"), commonInfo), commonInfo))
	}

	tenantID, err := strconv.Atoi(commonInfo.TenantID)
	if err != nil {
		return RenderError(c, partials.ErrorMessage(i18n.T(c.Request().Context(), "tenants.could_not_convert_to_int", err.Error()), true))
	}
	settings, err := h.Model.GetNetbirdSettings(tenantID)
	if err != nil {
		return RenderError(c, partials.ErrorMessage(i18n.T(c.Request().Context(), "netbird.could_not_get_settings", err.Error()), true))
	}

	p := partials.NewPaginationAndSort(0)
	return RenderView(c, computers_views.InventoryIndex(" | Deploy", computers_views.ComputerUpdates(c, p, agent, commonInfo, settings.AccessToken != "", h.IsAgentOffline(c)), commonInfo))
}

// ComputerListUpdates asks the agent for its available updates and the result of its last update run
func (h *Handler) ComputerListUpdates(c echo.Context) error {
	return h.renderComputerAvailableUpdates(c, "")
}

// ComputerUpdatePackages asks the agent to update the selected packages, or every package if none is selected
func (h *Handler) ComputerUpdatePackages(c echo.Context) error {
	commonInfo, err := h.GetCommonInfo(c)
	if err != nil {
		return err
	}

	agentID := c.Param("uuid")
	if agentID == "" {
		return RenderError(c, partials.ErrorMessage(i18n.T(c.Request().Context(), "agents.no_empty_id"), false))
	}

	// The agent must belong to the current organization and site
	if _, err := h.Model.GetAgentById(agentID, commonInfo); err != nil {
		return RenderError(c, partials.ErrorMessage(err.Error(), false))
	}

	if h.NATSConnection == nil || !h.NATSConnection.IsConnected() {
		return RenderError(c, partials.ErrorMessage(i18n.T(c.Request().Context(), "nats.not_connected"), false))
	}

	packages := []openuem_nats.AvailableUpdate{}
	if c.FormValue("updateAll") != "true" {
		form, err := c.FormParams()
		if err != nil {
			return RenderError(c, partials.ErrorMessage(err.Error(), false))
		}

		for _, value := range form["packages"] {
			p := openuem_nats.AvailableUpdate{}
			if err := json.Unmarshal([]byte(value), &p); err != nil {
				return RenderError(c, partials.ErrorMessage(err.Error(), false))
			}
			packages = append(packages, p)
		}

		if len(packages) == 0 {
			return RenderError(c, partials.ErrorMessage(i18n.T(c.Request().Context(), "package_updates.no_packages_selected"), false))
		}
	}

	if err := h.requestAgentPackageUpdates(agentID, packages); err != nil {
		return RenderError(c, partials.ErrorMessage(updateRequestErrorMessage(c, err), false))
	}

	return h.renderComputerAvailableUpdates(c, i18n.T(c.Request().Context(), "package_updates.requested"))
}

func (h *Handler) renderComputerAvailableUpdates(c echo.Context, successMessage string) error {
	commonInfo, err := h.GetCommonInfo(c)
	if err != nil {
		return err
	}

	agentID := c.Param("uuid")
	if agentID == "" {
		return RenderError(c, partials.ErrorMessage(i18n.T(c.Request().Context(), "agents.no_empty_id"), false))
	}

	// The agent must belong to the current organization and site
	if _, err := h.Model.GetAgentById(agentID, commonInfo); err != nil {
		return RenderError(c, partials.ErrorMessage(err.Error(), false))
	}

	if h.NATSConnection == nil || !h.NATSConnection.IsConnected() {
		return RenderError(c, partials.ErrorMessage(i18n.T(c.Request().Context(), "nats.not_connected"), false))
	}

	msg, err := h.NATSConnection.Request("agent.listpackageupdates."+agentID, nil, listPackageUpdatesTimeout)
	if err != nil {
		return RenderError(c, partials.ErrorMessage(updateRequestErrorMessage(c, err), false))
	}

	response := openuem_nats.AvailableUpdatesResponse{}
	if err := json.Unmarshal(msg.Data, &response); err != nil {
		return RenderError(c, partials.ErrorMessage(fmt.Sprintf("could not read the agent's response: %v", err), false))
	}

	return RenderView(c, computers_views.AvailableUpdates(agentID, &response, successMessage, commonInfo))
}
