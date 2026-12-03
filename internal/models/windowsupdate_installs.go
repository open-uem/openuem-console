package models

import (
	"context"
	"strconv"

	ent "github.com/open-uem/ent"
	"github.com/open-uem/ent/agent"
	"github.com/open-uem/ent/systemupdate"
	"github.com/open-uem/ent/windowsupdateinstall"
	"github.com/open-uem/ent/site"
	"github.com/open-uem/ent/tenant"
	"github.com/open-uem/openuem-console/internal/views/partials"
)

func (m *Model) GetWindowsUpdateInstalls(agentId string, c *partials.CommonInfo) ([]*ent.WindowsUpdateInstall, error) {
	var query *ent.WindowsUpdateInstallQuery

	siteID, err := strconv.Atoi(c.SiteID)
	if err != nil {
		return nil, err
	}
	tenantID, err := strconv.Atoi(c.TenantID)
	if err != nil {
		return nil, err
	}

	if siteID == -1 {
		query = m.Client.WindowsUpdateInstall.Query().Where(windowsupdateinstall.HasOwnerWith(agent.ID(agentId), agent.HasSiteWith(site.HasTenantWith(tenant.ID(tenantID)))))
	} else {
		query = m.Client.WindowsUpdateInstall.Query().Where(windowsupdateinstall.HasOwnerWith(agent.ID(agentId), agent.HasSiteWith(site.ID(siteID), site.HasTenantWith(tenant.ID(tenantID)))))
	}

	return query.Order(ent.Desc(windowsupdateinstall.FieldInstalledAt)).Limit(50).All(context.Background())
}

// IsRebootRequiredForAgent returns whether the agent reported that a reboot is
// pending to complete a Windows Update installation
func (m *Model) IsRebootRequiredForAgent(agentId string) (bool, error) {
	return m.Client.SystemUpdate.Query().
		Where(systemupdate.HasOwnerWith(agent.ID(agentId)), systemupdate.RebootRequiredEQ(true)).
		Exist(context.Background())
}
