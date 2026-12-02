package deploy_views

import (
	"testing"
	"time"

	openuem_nats "github.com/open-uem/nats"
	"github.com/stretchr/testify/assert"
)

func TestParseAction(t *testing.T) {
	for value, expected := range map[string]string{
		"true":          ActionInstall,
		"false":         ActionUninstall,
		ActionInstall:   ActionInstall,
		ActionUpdate:    ActionUpdate,
		ActionUninstall: ActionUninstall,
		ActionUpdateAll: ActionUpdateAll,
	} {
		action, ok := ParseAction(value)
		assert.True(t, ok, value)
		assert.Equal(t, expected, action, value)
	}

	for _, value := range []string{"", "remove", "TRUE"} {
		_, ok := ParseAction(value)
		assert.False(t, ok, value)
	}
}

func TestUpdateStatusRowStatus(t *testing.T) {
	started := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
	finished := started.Add(5 * time.Minute)

	for description, expected := range map[string]struct {
		row     UpdateStatusRow
		status  string
		failure bool
	}{
		"a run in progress": {
			row:     UpdateStatusRow{Reachable: true, Run: &openuem_nats.UpdateRun{Started: started}},
			status:  UpdateRunStatusRunning,
			failure: false,
		},
		"an online agent without support for software updates": {
			row:     UpdateStatusRow{Online: true},
			status:  UpdateRunStatusUnsupported,
			failure: false,
		},
		"an offline agent with a queued request": {
			row:     UpdateStatusRow{Queued: true},
			status:  UpdateRunStatusQueued,
			failure: false,
		},
		"an offline agent": {
			row:     UpdateStatusRow{},
			status:  UpdateRunStatusOffline,
			failure: false,
		},
		"an online agent with a queued request": {
			row:     UpdateStatusRow{Reachable: true, Queued: true},
			status:  UpdateRunStatusRequested,
			failure: false,
		},
		"a reachable agent that never ran an update": {
			row:     UpdateStatusRow{Reachable: true},
			status:  UpdateRunStatusNever,
			failure: false,
		},
		"a run that couldn't be performed": {
			row:     UpdateStatusRow{Reachable: true, Run: &openuem_nats.UpdateRun{Started: started, Finished: finished, Error: "could not list updates"}},
			status:  UpdateRunStatusFailed,
			failure: true,
		},
		"a run with a package that failed to update": {
			row: UpdateStatusRow{Reachable: true, Run: &openuem_nats.UpdateRun{
				Started: started, Finished: finished, Total: 2,
				Results: []openuem_nats.UpdateResult{{Failed: true}, {UpToDate: true}},
			}},
			status:  UpdateRunStatusFailed,
			failure: false,
		},
		"a run that updated everything": {
			row: UpdateStatusRow{Reachable: true, Run: &openuem_nats.UpdateRun{
				Started: started, Finished: finished, Total: 1,
				Results: []openuem_nats.UpdateResult{{UpToDate: true}},
			}},
			status:  UpdateRunStatusFinished,
			failure: false,
		},
	} {
		assert.Equal(t, expected.status, expected.row.Status(), description)
		assert.Equal(t, expected.failure, expected.row.HasUpdateRunFailures(), description)
	}
}
