package views

import (
	"github.com/gohugoio/locales"
	"github.com/gohugoio/locales/ar"
	"github.com/gohugoio/locales/cs"
	"github.com/gohugoio/locales/de"
	"github.com/gohugoio/locales/en"
	"github.com/gohugoio/locales/es"
	"github.com/invopop/ctxi18n/i18n"
	"github.com/labstack/echo/v4"
)

func GetTranslatorForDates(c echo.Context) locales.Translator {
	var l locales.Translator

	i18nCode := i18n.GetLocale(c.Request().Context()).Code().String()

	switch i18nCode {
	case "ar":
		l = ar.New()
	case "cs":
		l = cs.New()
	case "es":
		l = es.New()
	case "de":
		l = de.New()
	default:
		l = en.New()
	}
	return l
}
