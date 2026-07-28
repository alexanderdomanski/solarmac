package menubar

import (
	"fmt"
	"strings"
	"time"

	"go.domanski.cloud/solarmac/internal/display"

	"github.com/caseymrm/menuet/v2"
)

// titleSeparator joins the values shown in the menu bar.
const titleSeparator = " · "

// value is one fetched measurement ready for rendering. It is deliberately free of any
// source specifics, so the Home Assistant poller and the scraper can share the builders.
type value struct {
	// Style is the presentation configured for this value.
	Style display.Style
	// Label is the name the source knows this value by, used when Style.Label is empty.
	Label string
	// Raw is the value as the source reported it. Empty means it could not be fetched.
	Raw string
	// Unit is the unit the source reported, if any.
	Unit string
}

// buildTitle renders the menu bar title. A value that could not be fetched becomes a
// placeholder instead of suppressing the whole title, because one flapping sensor
// should not hide the others.
func buildTitle(values []value, renderer display.Renderer) string {
	if len(values) == 0 {
		return display.Unavailable
	}

	parts := make([]string, 0, len(values))
	for _, v := range values {
		parts = append(parts, renderer.Render(v.Style, v.Raw, v.Unit))
	}

	return strings.Join(parts, titleSeparator)
}

// buildMenu renders the dropdown: one row per value, then a status section stating when
// the values were last refreshed and what went wrong, if anything. Without the timestamp
// a stalled poller is invisible, since the menu bar would keep showing its last values.
func buildMenu(values []value, renderer display.Renderer, updated time.Time, lastErr error) []menuet.MenuItem {
	items := make([]menuet.MenuItem, 0, len(values)+3)

	for _, v := range values {
		// No Monospaced here on purpose: the labels have different lengths, so the
		// values would not line up anyway, and a monospaced row looks foreign in a
		// macOS menu. Real alignment would need padded labels, which is worse.
		items = append(items, menuet.Regular{Text: row(v, renderer)})
	}

	items = append(items, menuet.Separator{})
	items = append(items, menuet.Regular{Text: "Updated " + updateTime(updated)})

	if lastErr != nil {
		items = append(items, menuet.Regular{Text: "Last error: " + lastErr.Error()})
	}

	return items
}

// row renders one dropdown line, prefixing the label when there is one.
func row(v value, renderer display.Renderer) string {
	rendered := renderer.Render(v.Style, v.Raw, v.Unit)

	label := v.Style.Label
	if label == "" {
		label = v.Label
	}
	if label == "" {
		return rendered
	}

	return fmt.Sprintf("%s: %s", label, rendered)
}

// updateTime formats the timestamp of the last successful refresh.
func updateTime(updated time.Time) string {
	if updated.IsZero() {
		return "never"
	}

	return updated.Format("15:04:05")
}
