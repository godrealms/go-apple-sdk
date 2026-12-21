package naming

import "testing"

func TestPascalCase(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		// Pure camelCase input (OpenAPI resource names are always this form)
		{"apps", "Apps"},
		{"analyticsReports", "AnalyticsReports"},
		{"appStoreVersions", "AppStoreVersions"},
		{"customerReviewResponses", "CustomerReviewResponses"},
		// Edge: already PascalCase
		{"App", "App"},
		// Edge: empty
		{"", ""},
		// Edge: single char
		{"a", "A"},
	}
	for _, c := range cases {
		if got := PascalCase(c.in); got != c.want {
			t.Errorf("PascalCase(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestCamelCase(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"AnalyticsReports", "analyticsReports"},
		{"App", "app"},
		{"A", "a"},
		{"", ""},
	}
	for _, c := range cases {
		if got := CamelCase(c.in); got != c.want {
			t.Errorf("CamelCase(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestPascalCase_Acronyms(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"bundleId", "BundleID"},
		{"appId", "AppID"},
		{"purchaseUrl", "PurchaseURL"},
		{"subscriptionStatusUrl", "SubscriptionStatusURL"},
		{"apiKey", "APIKey"},
		{"jsonWebToken", "JSONWebToken"},
		{"isJwtExpired", "IsJWTExpired"},
		{"jwtToken", "JWTToken"},
		// Acronym at end-of-word only: should NOT eat substrings of
		// longer words. "widget" must stay "Widget", not "WIDGetIDen".
		{"widget", "Widget"},
		{"idle", "Idle"},
		// False-positive guards: English words that END in acronym
		// characters must NOT be rewritten, because the split-then-
		// exact-match rule only touches isolated words.
		{"rapid", "Rapid"},
		{"valid", "Valid"},
		{"android", "Android"},
		{"squid", "Squid"},
		// Acronym at head of compound: "apiKey" -> ["Api","Key"]
		// -> "API" + "Key" -> "APIKey" (already covered, but make
		// the head-position intent explicit).
		{"apiResponse", "APIResponse"},
		{"v2Url", "V2URL"},
		{"customerReviewResponseV1Id", "CustomerReviewResponseV1ID"},
	}
	for _, c := range cases {
		if got := PascalCase(c.in); got != c.want {
			t.Errorf("PascalCase(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// TestAcronymsLongestFirst guards the longest-first ordering
// invariant documented on the acronyms var. If someone adds a new
// acronym out of order (e.g., "JS" after "JSON"), this test fails
// loudly instead of silently producing wrong output.
func TestAcronymsLongestFirst(t *testing.T) {
	for i := 1; i < len(acronyms); i++ {
		if len(acronyms[i]) > len(acronyms[i-1]) {
			t.Errorf("acronyms[%d]=%q is longer than acronyms[%d]=%q; list must be longest-first",
				i, acronyms[i], i-1, acronyms[i-1])
		}
	}
}

func TestSnakeCase(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"", ""},
		{"apps", "apps"},
		{"analyticsReports", "analytics_reports"},
		{"bundleIds", "bundle_ids"},
		{"HTTPServer", "http_server"},
		{"app-store.v2", "app_store_v2"},
	}
	for _, c := range cases {
		if got := SnakeCase(c.in); got != c.want {
			t.Errorf("SnakeCase(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestEnumConstName(t *testing.T) {
	cases := []struct {
		typeName, val, want string
	}{
		{"Platform", "IOS", "PlatformIos"},
		{"Platform", "MAC_OS", "PlatformMacOs"},
		{"Status", "API_URL", "StatusAPIURL"},
		{"Empty", "---", "EmptyValue"},
	}
	for _, c := range cases {
		if got := EnumConstName(c.typeName, c.val); got != c.want {
			t.Errorf("EnumConstName(%q, %q) = %q, want %q", c.typeName, c.val, got, c.want)
		}
	}
}

func TestSafeParamName(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"", "param"},
		{"id", "id"},
		{"type", "typeParam"},
		{"foo_bar", "fooBar"},
	}
	for _, c := range cases {
		if got := SafeParamName(c.in); got != c.want {
			t.Errorf("SafeParamName(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestPascalCase_Delimited(t *testing.T) {
	if got, want := PascalCase("foo_bar-baz.API"), "FooBarBazAPI"; got != want {
		t.Errorf("PascalCase delimited = %q, want %q", got, want)
	}
}
