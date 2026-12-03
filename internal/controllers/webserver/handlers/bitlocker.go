package handlers

import (
	"encoding/json"
	"fmt"
	"regexp"
	"time"

	"github.com/invopop/ctxi18n/i18n"
	"github.com/labstack/echo/v4"
	openuem_nats "github.com/open-uem/nats"
	"github.com/open-uem/openuem-console/internal/views/partials"
)

var bitLockerDriveRegex = regexp.MustCompile(`^[A-Za-z]:$`)

func validBitLockerConsoleAction(action string) bool {
	switch action {
	case openuem_nats.BitLockerEncrypt,
		openuem_nats.BitLockerSuspend,
		openuem_nats.BitLockerResume,
		openuem_nats.BitLockerDecrypt,
		openuem_nats.BitLockerEnableAutoUnlock,
		openuem_nats.BitLockerDisableAutoUnlock,
		openuem_nats.BitLockerChangePassphrase:
		return true
	default:
		return false
	}
}

func (h *Handler) BitLockerAction(c echo.Context) error {
	if h.NATSConnection == nil || !h.NATSConnection.IsConnected() {
		return RenderError(c, partials.ErrorMessage(i18n.T(c.Request().Context(), "nats.not_connected"), false))
	}

	agentID := c.Param("uuid")
	if agentID == "" {
		return RenderError(c, partials.ErrorMessage("an error occurred getting uuid param", false))
	}

	action := openuem_nats.BitLockerAction{
		Action:        c.FormValue("action"),
		Drive:         c.FormValue("drive"),
		Passphrase:    c.FormValue("passphrase"),
		NewPassphrase: c.FormValue("new_passphrase"),
	}

	if !validBitLockerConsoleAction(action.Action) {
		return RenderError(c, partials.ErrorMessage(i18n.T(c.Request().Context(), "inventory.logical_disk.bitlocker_invalid_action"), false))
	}

	if !bitLockerDriveRegex.MatchString(action.Drive) {
		return RenderError(c, partials.ErrorMessage(i18n.T(c.Request().Context(), "inventory.logical_disk.bitlocker_invalid_drive"), false))
	}

	if action.Action == openuem_nats.BitLockerEncrypt && action.Passphrase != "" && len(action.Passphrase) < 8 {
		return RenderError(c, partials.ErrorMessage(i18n.T(c.Request().Context(), "inventory.logical_disk.bitlocker_passphrase_length"), false))
	}

	if action.Action == openuem_nats.BitLockerChangePassphrase {
		if len(action.NewPassphrase) < 8 {
			return RenderError(c, partials.ErrorMessage(i18n.T(c.Request().Context(), "inventory.logical_disk.bitlocker_passphrase_length"), false))
		}
	}

	data, err := json.Marshal(action)
	if err != nil {
		return RenderError(c, partials.ErrorMessage(i18n.T(c.Request().Context(), "inventory.logical_disk.bitlocker_could_not_marshal"), false))
	}

	msg, err := h.NATSConnection.Request(fmt.Sprintf("agent.bitlocker.%s", agentID), data, time.Duration(h.NATSTimeout)*time.Second)
	if err != nil {
		return RenderError(c, partials.ErrorMessage(i18n.T(c.Request().Context(), "nats.request_error", err.Error()), true))
	}

	result := openuem_nats.BitLockerResult{}
	if err := json.Unmarshal(msg.Data, &result); err != nil {
		return RenderError(c, partials.ErrorMessage(i18n.T(c.Request().Context(), "inventory.logical_disk.bitlocker_could_not_unmarshal"), false))
	}

	if !result.Success {
		message := result.Message
		if message == "" {
			message = i18n.T(c.Request().Context(), "inventory.logical_disk.bitlocker_action_failed")
		}
		return RenderError(c, partials.ErrorMessage(message, false))
	}

	return RenderSuccess(c, partials.SuccessMessage(result.Message))
}
