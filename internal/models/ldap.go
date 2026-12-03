package models

import (
	"context"

	"github.com/open-uem/openuem-console/internal/ldap"
	"github.com/open-uem/utils"
)

// SaveLDAPSettings stores the LDAP connection settings in the Authentication entity.
// The bind password is encrypted with the encryption master key before it is stored.
// An empty bindPassword keeps the currently stored password unchanged.
func (m *Model) SaveLDAPSettings(server string, port int, useTLS bool, skipVerify bool, bindDN string, bindPassword string, baseDN string, userFilter string, encryptionMasterKey string) error {
	s, err := m.Client.Authentication.Query().Only(context.Background())
	if err != nil {
		return err
	}

	update := m.Client.Authentication.UpdateOneID(s.ID).
		SetLdapServer(server).
		SetLdapPort(port).
		SetLdapUseTLS(useTLS).
		SetLdapSkipVerify(skipVerify).
		SetLdapBindDn(bindDN).
		SetLdapBaseDn(baseDN).
		SetLdapUserFilter(userFilter)

	if bindPassword != "" {
		if encryptionMasterKey != "" {
			encrypted, err := utils.EncryptSensitiveField(bindPassword, encryptionMasterKey)
			if err != nil {
				return err
			}
			update.SetLdapBindPassword(encrypted)
		} else {
			update.SetLdapBindPassword(bindPassword)
		}
	}

	return update.Exec(context.Background())
}

// GetLDAPSettings returns the LDAP settings with the bind password decrypted.
func (m *Model) GetLDAPSettings(encryptionMasterKey string) (ldap.Settings, error) {
	s, err := m.Client.Authentication.Query().Only(context.Background())
	if err != nil {
		return ldap.Settings{}, err
	}

	settings := ldap.Settings{
		Server:     s.LdapServer,
		Port:       s.LdapPort,
		UseTLS:     s.LdapUseTLS,
		SkipVerify: s.LdapSkipVerify,
		BindDN:     s.LdapBindDn,
		BaseDN:     s.LdapBaseDn,
		UserFilter: s.LdapUserFilter,
	}

	if s.LdapBindPassword != "" {
		if encryptionMasterKey != "" {
			password, err := utils.DecryptSensitiveField(s.LdapBindPassword, encryptionMasterKey)
			if err != nil {
				return ldap.Settings{}, err
			}
			settings.BindPassword = password
		} else {
			settings.BindPassword = s.LdapBindPassword
		}
	}

	return settings, nil
}

// IsLDAPConfigured reports if the minimum settings needed to search a directory are present.
func (m *Model) IsLDAPConfigured() bool {
	s, err := m.Client.Authentication.Query().Only(context.Background())
	if err != nil {
		return false
	}

	return s.LdapServer != "" && s.LdapBaseDn != ""
}
