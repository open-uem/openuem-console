package handlers

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/invopop/ctxi18n/i18n"
	"github.com/labstack/echo/v4"
	"github.com/open-uem/openuem-console/internal/ldap"
	"github.com/open-uem/openuem-console/internal/views/admin_views"
	"github.com/open-uem/openuem-console/internal/views/partials"
)

// LDAPImportPage renders the wizard used to search and import users from LDAP.
func (h *Handler) LDAPImportPage(c echo.Context) error {
	commonInfo, err := h.GetCommonInfo(c)
	if err != nil {
		return err
	}

	if !h.Model.IsLDAPConfigured() {
		return RenderError(c, partials.ErrorMessage(i18n.T(c.Request().Context(), "ldap.not_configured"), false))
	}

	return RenderView(c, admin_views.LDAPImportIndex(" | LDAP Import", admin_views.LDAPImport(c, commonInfo), commonInfo))
}

// LDAPSearch searches the directory and renders the preview table with the users found.
func (h *Handler) LDAPSearch(c echo.Context) error {
	search := strings.TrimSpace(c.FormValue("ldap-search"))

	settings, err := h.Model.GetLDAPSettings(h.EncryptionMasterKey)
	if err != nil {
		return RenderError(c, partials.ErrorMessage(err.Error(), false))
	}

	users, err := ldap.SearchUsers(settings, search, 500)
	if err != nil {
		return RenderError(c, partials.ErrorMessage(err.Error(), false))
	}

	if len(users) == 0 {
		return RenderError(c, partials.ErrorMessage(i18n.T(c.Request().Context(), "ldap.no_users_found"), false))
	}

	return RenderView(c, admin_views.LDAPSearchResults(c, users))
}

// LDAPImport creates OpenUEM accounts for the selected directory users.
func (h *Handler) LDAPImport(c echo.Context) error {
	if err := c.Request().ParseForm(); err != nil {
		return RenderError(c, partials.ErrorMessage(err.Error(), false))
	}

	selected := c.Request().Form["selected"]
	if len(selected) == 0 {
		return RenderError(c, partials.ErrorMessage(i18n.T(c.Request().Context(), "ldap.no_users_selected"), false))
	}

	authType := c.FormValue("auth-type")
	if authType == "" {
		authType = admin_views.CERTIFICATES_AUTH
	}

	uids := c.Request().Form["uid"]
	names := c.Request().Form["name"]
	emails := c.Request().Form["email"]
	phones := c.Request().Form["phone"]

	selectedSet := map[string]bool{}
	for _, uid := range selected {
		selectedSet[uid] = true
	}

	errors := []string{}
	imported := 0

	for i, uid := range uids {
		if !selectedSet[uid] {
			continue
		}

		name, email, phone := "", "", ""
		if i < len(names) {
			name = names[i]
		}
		if i < len(emails) {
			email = emails[i]
		}
		if i < len(phones) {
			phone = phones[i]
		}

		if email == "" {
			errors = append(errors, fmt.Sprintf("%s: %s", uid, i18n.T(c.Request().Context(), "ldap.user_without_email")))
			continue
		}

		u, err := h.Model.AddUser(uid, name, email, phone, "", authType)
		if err != nil {
			errors = append(errors, err.Error())
			continue
		}

		switch authType {
		case admin_views.CERTIFICATES_AUTH:
			if err := h.sendConfirmationEmail(c, u); err != nil {
				errors = append(errors, fmt.Sprintf("%s: %s", uid, err.Error()))
				continue
			}
		case admin_views.PASSWORD_AUTH:
			if err := h.sendLinkToGeneratePassword(c, u); err != nil {
				errors = append(errors, fmt.Sprintf("%s: %s", uid, err.Error()))
				continue
			}
		}

		imported++
	}

	if len(errors) > 0 {
		return RenderError(c, partials.ErrorMessage(i18n.T(c.Request().Context(), "users.import_wrong_users", strings.Join(errors, ",")), false))
	}

	return h.ListUsers(c, i18n.T(c.Request().Context(), "ldap.import_success", imported), "")
}

// LDAPTestConnection tests the LDAP connection using the form values, falling back
// to the stored bind password when the form field is empty.
func (h *Handler) LDAPTestConnection(c echo.Context) error {
	port, err := strconv.Atoi(c.FormValue("authentication-ldap-port"))
	if err != nil || port <= 0 {
		port = 389
	}

	settings := ldap.Settings{
		Server:       strings.TrimSpace(c.FormValue("authentication-ldap-server")),
		Port:         port,
		UseTLS:       c.FormValue("authentication-ldap-use-tls") == "true",
		SkipVerify:   c.FormValue("authentication-ldap-skip-verify") == "true",
		BindDN:       strings.TrimSpace(c.FormValue("authentication-ldap-bind-dn")),
		BindPassword: c.FormValue("authentication-ldap-bind-password"),
		BaseDN:       strings.TrimSpace(c.FormValue("authentication-ldap-base-dn")),
	}

	if settings.BindPassword == "" {
		saved, err := h.Model.GetLDAPSettings(h.EncryptionMasterKey)
		if err == nil {
			settings.BindPassword = saved.BindPassword
		}
	}

	if err := ldap.TestConnection(settings); err != nil {
		return RenderError(c, partials.ErrorMessage(err.Error(), false))
	}

	return RenderView(c, partials.SuccessMessage(i18n.T(c.Request().Context(), "ldap.test_success")))
}
