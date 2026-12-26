package widgets

import (
	"maps"
	"net/url"
	"regexp"
	"slices"
)

// StripURLSecrets removes the query and the user info from every URL in a
// decoded widget config. Keys often live there (?apikey=..., private feed
// URLs), and neither an assistant nor a viewer of a shared board has use
// for them.
func StripURLSecrets(value any) any {
	return mapStrings(value, func(v string) string {
		u, err := url.Parse(v)
		switch {
		case err == nil && u.Host != "" && (u.RawQuery != "" || u.User != nil):
			u.RawQuery, u.User, u.Fragment = "", nil, ""
			return u.String()
		case err != nil && loneURL.MatchString(v):
			// A URL that doesn't parse (a bad escape such as #%zz) is dropped,
			// not passed on with its secrets
			return ""
		}
		// Other text, such as a note, keeps its links without user info
		return stripUserInfo(v)
	})
}

// RestoreURLSecrets puts back what StripURLSecrets took out: every string in
// value that is a stored string without its secrets becomes that string
// again. Two stored strings that strip to the same one come back in order.
func RestoreURLSecrets(value, stored any) any {
	originals := map[string][]string{}
	mapStrings(stored, func(v string) string {
		if stripped, _ := StripURLSecrets(v).(string); stripped != "" {
			originals[stripped] = append(originals[stripped], v)
		}
		return v
	})
	return mapStrings(value, func(v string) string {
		found := originals[v]
		if len(found) == 0 {
			return v
		}
		if len(found) > 1 {
			originals[v] = found[1:]
		}
		return found[0]
	})
}

// loneURL is a string that is one URL with a host (scheme:// or //), not
// text that has one in it
var loneURL = regexp.MustCompile(`^\s*(?:[a-zA-Z][a-zA-Z0-9+.-]*:)?//\S*\s*$`)

// userInfo is the user info of a URL anywhere in a text (scheme://user:pw@,
// or //user:pw@ at the start or after a space, quote or bracket), up to the
// last @ before the path, query or fragment
var userInfo = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://|(?:^|[\s"'(<\[=])//)[^\s/?#]*@`)

func stripUserInfo(v string) string { return userInfo.ReplaceAllString(v, "${1}") }

// StripURLUserInfo removes only the user info from every URL in a decoded
// widget config, also from links in a text such as a note. The browser
// renders these configs, so the rest of a link stays.
func StripURLUserInfo(value any) any {
	return mapStrings(value, stripUserInfo)
}

// mapStrings replaces every string in a decoded JSON value with f's result,
// in a fixed order
func mapStrings(value any, f func(string) string) any {
	switch v := value.(type) {
	case map[string]any:
		for _, key := range slices.Sorted(maps.Keys(v)) {
			v[key] = mapStrings(v[key], f)
		}
	case []any:
		for i, item := range v {
			v[i] = mapStrings(item, f)
		}
	case string:
		return f(v)
	}
	return value
}
