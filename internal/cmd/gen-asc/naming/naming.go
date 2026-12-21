// Package naming converts OpenAPI identifier strings (lowerCamelCase)
// to Go identifiers (UpperCamelCase / PascalCase), preserving a
// curated set of acronyms (URL, ID, API, JWT, JSON) in all-caps.
//
// All functions are pure, safe for concurrent use, and deterministic.
package naming

import (
	"strings"
	"unicode"
)

// PascalCase converts a lowerCamelCase identifier such as
// "analyticsReports" into "AnalyticsReports". It is the identity
// function on already-PascalCase input. Empty input returns empty
// output.
//
// Input contract: s must be lowerCamelCase. Inputs containing "-" or "_"
// are split on those delimiters and each word is capitalized.
//
// Acronym handling (URL / ID / …) lives in applyAcronyms and is
// applied as a post-processing step so the rules stay in one place.
func PascalCase(s string) string {
	if s == "" {
		return ""
	}
	if strings.ContainsAny(s, "_-.") {
		parts := strings.FieldsFunc(s, func(r rune) bool {
			return r == '_' || r == '-' || r == '.'
		})
		var b strings.Builder
		for _, p := range parts {
			if p == "" {
				continue
			}
			runes := []rune(p)
			// If the segment is ALL_CAPS (e.g. from SCREAMING_SNAKE_CASE),
			// lowercase the tail before applying acronym rules.
			if isAllUpper(p) {
				p = strings.ToLower(p)
				runes = []rune(p)
			}
			runes[0] = unicode.ToUpper(runes[0])
			b.WriteString(applyAcronyms(string(runes)))
		}
		return b.String()
	}
	runes := []rune(s)
	runes[0] = unicode.ToUpper(runes[0])
	return applyAcronyms(string(runes))
}

func isAllUpper(s string) bool {
	hasLetter := false
	for _, r := range s {
		if unicode.IsLetter(r) {
			hasLetter = true
			if !unicode.IsUpper(r) {
				return false
			}
		}
	}
	return hasLetter
}

// SnakeCase converts a camelCase or PascalCase identifier such as
// "analyticsReports" or "BundleIDs" into "analytics_reports" or "bundle_ids".
func SnakeCase(s string) string {
	if s == "" {
		return ""
	}
	runes := []rune(s)
	var b strings.Builder
	for i, r := range runes {
		if r == '-' || r == '.' || r == ' ' {
			b.WriteByte('_')
			continue
		}
		if unicode.IsUpper(r) {
			if i > 0 {
				prev := runes[i-1]
				nextLower := i+1 < len(runes) && unicode.IsLower(runes[i+1])
				if unicode.IsLower(prev) || unicode.IsDigit(prev) || (unicode.IsUpper(prev) && nextLower) {
					b.WriteByte('_')
				}
			}
			b.WriteRune(unicode.ToLower(r))
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// EnumConstName builds a Go constant name for an enum value belonging to
// typeName, e.g. ("Platform", "MAC_OS") -> "PlatformMacOS".
func EnumConstName(typeName, value string) string {
	var b strings.Builder
	b.WriteString(typeName)
	parts := strings.FieldsFunc(value, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	if len(parts) == 0 {
		b.WriteString("Value")
		return b.String()
	}
	for _, p := range parts {
		if isAllUpper(p) {
			p = strings.ToLower(p)
		}
		runes := []rune(p)
		runes[0] = unicode.ToUpper(runes[0])
		b.WriteString(applyAcronyms(string(runes)))
	}
	return b.String()
}

// SafeParamName turns an OpenAPI parameter name into a safe Go parameter
// identifier (avoiding Go keywords such as "type", "range", "func").
func SafeParamName(s string) string {
	if s == "" {
		return "param"
	}
	var name string
	if strings.ContainsAny(s, "_-.") {
		name = CamelCase(PascalCase(s))
	} else {
		runes := []rune(s)
		runes[0] = unicode.ToLower(runes[0])
		name = string(runes)
	}
	switch name {
	case "type", "func", "range", "map", "chan", "select", "case", "default",
		"switch", "var", "const", "struct", "interface", "package", "import",
		"return", "go", "defer", "if", "else", "for", "break", "continue",
		"goto", "fallthrough", "ctx", "query", "body", "s":
		return name + "Param"
	}
	return name
}

// CamelCase lowercases the first rune of s, turning Go PascalCase
// identifiers such as "AnalyticsReports" into JSON-tag values such
// as "analyticsReports". It is NOT the inverse of PascalCase once
// Task 3's acronym carve-outs are active: CamelCase(PascalCase("appId"))
// is not guaranteed to equal "appId". Use it only for emitting JSON
// tags from a Go field name you already know is safe.
func CamelCase(s string) string {
	if s == "" {
		return ""
	}
	runes := []rune(s)
	runes[0] = unicode.ToLower(runes[0])
	return string(runes)
}
