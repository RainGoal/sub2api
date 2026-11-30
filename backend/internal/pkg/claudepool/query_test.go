package claudepool

import (
	"net/http"
	"strings"
	"testing"
)

func TestValidateGatewayConfiguration(t *testing.T) {
	for _, pair := range [][2]string{
		{"https://op.privapi.cc", "https://op.privapi.cc"},
		{" \thttps://op.privapi.cc/\r\n", "https://op.privapi.cc"},
		{"https://op.privapi.cc:8443/", "https://op.privapi.cc:8443"},
		{"https://[::1]:8443/", "https://[::1]:8443"},
	} {
		if origin, err := NormalizeOrigin(pair[0]); err != nil || origin != pair[1] {
			t.Errorf("normalize %q: got %q, want %q (error: %v)", pair[0], origin, pair[1], err)
		}
	}
	for _, origin := range []string{
		"http://op.privapi.cc", "https://op.privapi.cc//", "https://op.privapi.cc/open", "https://op.privapi.cc?",
		"https://op.privapi.cc#", "https://op.privapi.cc/%2f", "https://user@op.privapi.cc",
		"https://op.privapi.cc/?q=1", "https://op.privapi.cc/#fragment",
		"https://:443", "https://[text]", "https://op.privapi.cc:", "https://op.privapi.cc:99999",
	} {
		if err := ValidateOrigin(origin); err == nil {
			t.Errorf("invalid origin accepted: %s", origin)
		}
	}
	if err := ValidateAccessKey(testAK); err != nil {
		t.Fatal(err)
	}
	if err := ValidateSecretKey(testSK); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []string{testSK + "=", testSK + "\n", strings.TrimSuffix(testSK, "A"), strings.TrimSuffix(testSK, "A") + "B"} {
		if err := ValidateSecretKey(invalid); err == nil || strings.Contains(err.Error(), invalid) {
			t.Fatal("invalid secret-key result")
		}
	}
	if err := ValidateAccessKey(testSK); err == nil || strings.Contains(err.Error(), testSK) {
		t.Fatal("invalid access-key result")
	}
}

func TestValidateLogQueries(t *testing.T) {
	for _, input := range []LogQuery{
		{},
		{SessionID: " "},
		{RequestID: "invalid-uuid"},
		{UpstreamRequestID: strings.Repeat("文", 171)},
		{SessionID: strings.Repeat("文", 86)},
		{SessionID: "s", Cursor: strings.Repeat("x", 2049)},
		{SessionID: "s", PageSize: -1},
		{SessionID: "s", PageSize: 51},
		{SessionID: "s", From: -1},
		{SessionID: "s", From: 10, To: 10},
	} {
		wantError(t, ValidateLogQuery(&input), "INVALID_PARAMS", http.StatusBadRequest, "", 0)
	}
	input := LogQuery{RequestID: "94ce41ea-f38c-478a-869a-0dcde82dbbe7", From: 10, To: 11}
	if err := ValidateLogQuery(&input); err != nil || input.PageSize != 20 {
		t.Fatalf("default page size or valid query failed: %d, %v", input.PageSize, err)
	}
}

func TestValidateBanSessions(t *testing.T) {
	for _, input := range []string{"", " \t", "s\x7f", "s\u0085", strings.Repeat("文", 86)} {
		wantError(t, ValidateBanSession(input), "INVALID_PARAMS", http.StatusBadRequest, "", 0)
	}
	if err := ValidateBanSession(strings.Repeat("文", 85) + "x"); err != nil {
		t.Fatal(err)
	}
}
