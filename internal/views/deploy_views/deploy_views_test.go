package deploy_views

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/alexedwards/scs/v2"
	"github.com/invopop/ctxi18n"
	"github.com/invopop/ctxi18n/i18n"
	"github.com/labstack/echo/v4"
	openuem_nats "github.com/open-uem/nats"
	"github.com/open-uem/openuem-console/internal/controllers/sessions"
	"github.com/open-uem/openuem-console/internal/views"
	"github.com/open-uem/openuem-console/internal/views/filters"
	"github.com/open-uem/openuem-console/internal/views/locales"
	"github.com/open-uem/openuem-console/internal/views/partials"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeStore is a session store that keeps nothing, it's only needed for the session
// middleware of the render test
type fakeStore struct{}

func (fakeStore) Delete(token string) error                             { return nil }
func (fakeStore) Find(token string) ([]byte, bool, error)               { return nil, false, nil }
func (fakeStore) Commit(token string, b []byte, expiry time.Time) error { return nil }

// TestUpdateStatusRendersFilters renders the update status page with the filters of a
// dashboard visit: it checks the bundle of every locale loads and that the page shows
// the filter and sorting controls of every column and the status of every row
func TestUpdateStatusRendersFilters(t *testing.T) {
	require.NoError(t, ctxi18n.LoadWithDefault(locales.Content, "en"))

	started := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
	finished := started.Add(5 * time.Minute)
	rows := []UpdateStatusRow{
		{AgentID: "a1", Nickname: "client", OS: "windows", Reachable: true, Run: &openuem_nats.UpdateRun{Started: started, Finished: finished, Error: "could not list updates"}},
		{AgentID: "a2", Nickname: "server", OS: "linux", Reachable: true, Run: &openuem_nats.UpdateRun{Started: started, Finished: finished, Total: 2, Results: []openuem_nats.UpdateResult{{Failed: true}, {UpToDate: true}}}},
		{AgentID: "a3", Nickname: "laptop", OS: "windows", Reachable: true, Run: &openuem_nats.UpdateRun{Started: started, Finished: finished, Total: 1, Results: []openuem_nats.UpdateResult{{UpToDate: true}}}},
	}

	f := filters.SoftwareUpdateStatusFilter{Statuses: []string{UpdateRunStatusFailed}}

	// The page header reads the visitor's session, so the request goes through the
	// session middleware with a store that keeps nothing
	sm := scs.New()
	sm.Store = fakeStore{}

	var withSession *http.Request
	sm.LoadAndSave(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		withSession = r
	})).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/deploy/updatestatus", nil))

	ctx, err := ctxi18n.WithLocale(withSession.Context(), "en")
	require.NoError(t, err)

	e := echo.New()
	c := e.NewContext(withSession.WithContext(ctx), httptest.NewRecorder())

	commonInfo := &partials.CommonInfo{
		SM:         &sessions.SessionManager{Manager: sm},
		Translator: views.GetTranslatorForDates(c),
		TenantID:   "1",
		SiteID:     "-1",
	}

	p := partials.NewPaginationAndSort(5)
	p.NItems = len(rows)

	html := strings.Builder{}
	require.NoError(t, UpdateStatus(c, p, f, []string{"windows", "linux"}, rows, 5, 5, commonInfo).Render(ctx, &html))
	page := html.String()

	// The filters of the page
	assert.Contains(t, page, "filterByNickname")
	assert.Contains(t, page, "filterByAgentOS0")
	assert.Contains(t, page, "filterByStatus0")
	assert.Contains(t, page, UpdateRunStatusFailed)
	assert.Contains(t, page, i18n.T(ctx, "updatestatus.filter_by_status"))

	// The sorting of the columns
	assert.Contains(t, page, `title="Sort by name"`)
	assert.Contains(t, page, `title="Sort by os"`)
	assert.Contains(t, page, `title="Sort by status"`)
	assert.Contains(t, page, `title="Sort by last update run"`)

	// The statuses of the rows: a failed run, a run with failures and a finished one
	assert.Contains(t, page, i18n.T(ctx, "updatestatus.failed", "could not list updates"))
	assert.Contains(t, page, i18n.T(ctx, "updatestatus.finished_with_failures"))
	assert.Contains(t, page, i18n.T(ctx, "updatestatus.finished"))
}
