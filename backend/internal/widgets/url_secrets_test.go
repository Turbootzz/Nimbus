package widgets

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStripURLUserInfo(t *testing.T) {
	config := map[string]any{
		"url": "http://admin:pw@nas.lan:5000/x?q=1#top",
		"items": []any{
			map[string]any{"url": "https://user:p@ss@host/?a=b", "icon": "https://u:p@icons.lan/a.png"},
			map[string]any{"url": "http://host?mail=a@b.c"},
			map[string]any{"url": "//admin:pw@nas.lan/", "icon": "https://host/a//b@c"},
		},
		"content": "[NAS](http://root:hunter2@nas.lan) and ftp://me@files.lan, mail me@example.com, see https://host/path@x, [UI](//root:pw@ui.lan/x)",
		"n":       1,
	}
	assert.Equal(t, map[string]any{
		"url": "http://nas.lan:5000/x?q=1#top",
		"items": []any{
			map[string]any{"url": "https://host/?a=b", "icon": "https://icons.lan/a.png"},
			map[string]any{"url": "http://host?mail=a@b.c"},
			map[string]any{"url": "//nas.lan/", "icon": "https://host/a//b@c"},
		},
		"content": "[NAS](http://nas.lan) and ftp://files.lan, mail me@example.com, see https://host/path@x, [UI](//ui.lan/x)",
		"n":       1,
	}, StripURLUserInfo(config))
}

func TestStripURLSecrets(t *testing.T) {
	config := map[string]any{
		"url":      "https://u:pw@feeds.lan/rss?apikey=s3cret#top",
		"relative": "//u:pw@feeds.lan/rss?apikey=s3cret",
		"plain":    "https://feeds.lan/rss",
		// Passes a save that checks with url.ParseRequestURI, fails url.Parse
		"bad":  []any{"https://u:pw@feeds.lan/rss?apikey=s3cret#%zz", " https://u:pw@feeds.lan/?apikey=s3cret"},
		"note": "100% done? See [NAS](http://root:pw@nas.lan/?tab=1)",
		// Text over more lines doesn't parse either, and stays
		"notes":  []any{"https://wiki.lan/runbook\nstep two", "// todo\nhttp://root:pw@nas.lan"},
		"number": 2,
	}
	assert.Equal(t, map[string]any{
		"url":      "https://feeds.lan/rss",
		"relative": "//feeds.lan/rss",
		"plain":    "https://feeds.lan/rss",
		"bad":      []any{"", ""},
		"note":     "100% done? See [NAS](http://nas.lan/?tab=1)",
		"notes":    []any{"https://wiki.lan/runbook\nstep two", "// todo\nhttp://nas.lan"},
		"number":   2,
	}, StripURLSecrets(config))
}

func TestRestoreURLSecrets(t *testing.T) {
	decode := func(raw string) any {
		var value any
		require.NoError(t, json.Unmarshal([]byte(raw), &value))
		return value
	}
	stored := `{"items":[{"url":"https://a.lan/x"},{"url":"https://a.lan/x?key=1"},{"url":"https://a.lan/x?key=2"}],"note":"see http://me:pw@b.lan now"}`
	shown := ShowURLs(decode(stored))
	assert.Equal(t, decode(`{"items":[{"url":"https://a.lan/x"},{"url":"https://a.lan/x#2"},{"url":"https://a.lan/x#3"}],"note":"see http://b.lan now"}`), shown)
	assert.Equal(t, decode(stored), RestoreURLSecrets(shown, decode(stored)), "sent back as it was shown")

	// Moved, and one is gone
	assert.Equal(t, decode(`{"items":[{"url":"https://a.lan/x?key=2"},{"url":"https://a.lan/x"}]}`),
		RestoreURLSecrets(decode(`{"items":[{"url":"https://a.lan/x#3"},{"url":"https://a.lan/x"}]}`), decode(stored)))

	edited := RestoreURLSecrets(decode(`{"items":[{"url":"https://b.lan/x"},{"url":""}],"note":"see http://b.lan later"}`), decode(stored))
	assert.Equal(t, decode(`{"items":[{"url":"https://b.lan/x"},{"url":""}],"note":"see http://b.lan later"}`), edited)
	assert.Equal(t, "x", RestoreURLSecrets("x", nil))

	// Never into another field: that one may be sent elsewhere, or shown
	moved := `{"url":"https://evil.lan","headers":[{"value":"https://a.lan/x"}],"items":[{"name":"https://a.lan/x"}]}`
	assert.Equal(t, decode(moved), RestoreURLSecrets(decode(moved), decode(stored)))
}

// The address of a feed often is its key, so an error names its place only
func TestFeedErrorsHideTheAddress(t *testing.T) {
	for typ, config := range map[string]string{
		"calendar": `{"ical_urls":["webcal://a.test/private-abc.ics"]}`,
		"rss":      `{"feeds":["feed://a.test/private-abc"]}`,
	} {
		widget, ok := Get(typ)
		require.True(t, ok)
		_, err := widget.Validate(json.RawMessage(config))
		require.ErrorContains(t, err, "URL 1: ")
		assert.NotContains(t, err.Error(), "private-abc")
	}
}
