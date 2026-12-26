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

// RestoreURLSecrets puts back what StripURLSecrets took out: a string in
// value that is a string of the same field in stored without its secrets
// becomes that string again. Only the same field: a URL of one field in, say,
// a label would show its secrets. Items of a list may have moved; two stored
// strings that strip to the same one come back in order.
func RestoreURLSecrets(value, stored any) any {
	type hidden struct{ field, stripped string }
	originals := map[hidden][]string{}
	mapFields("", stored, func(field, v string) string {
		if stripped, _ := StripURLSecrets(v).(string); stripped != "" {
			originals[hidden{field, stripped}] = append(originals[hidden{field, stripped}], v)
		}
		return v
	})
	return mapFields("", value, func(field, v string) string {
		key := hidden{field, v}
		found := originals[key]
		if len(found) == 0 {
			return v
		}
		if len(found) > 1 {
			originals[key] = found[1:]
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

// mapStrings replaces every string in a decoded JSON value with f's result
func mapStrings(value any, f func(string) string) any {
	return mapFields("", value, func(_, v string) string { return f(v) })
}

// mapFields is mapStrings in a fixed order, and tells f which field a string
// is in: links[].url for the url of any item of links
func mapFields(field string, value any, f func(field, v string) string) any {
	switch v := value.(type) {
	case map[string]any:
		for _, key := range slices.Sorted(maps.Keys(v)) {
			v[key] = mapFields(field+"."+key, v[key], f)
		}
	case []any:
		for i, item := range v {
			v[i] = mapFields(field+"[]", item, f)
		}
	case string:
		return f(field, v)
	}
	return value
}
