package config

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestParseBarkConfig(t *testing.T) {
	const path = "../../config.example.json"
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var settings Config
	if err := json.Unmarshal(raw, &settings); err != nil {
		t.Fatal(err)
	}
	const endpoint = "https://bark.example/device-key"
	const icon = "https://spd.example/favicon.png?version=1"
	for _, tc := range []struct {
		name, barkURL, iconURL, wantURL, errorField string
	}{
		{name: "disabled"},
		{name: "enabled", barkURL: " " + endpoint + "/ ", iconURL: " " + icon + " ", wantURL: endpoint},
		{name: "missing icon URL", barkURL: endpoint, errorField: "bark_icon_url"},
		{name: "relative icon URL", barkURL: endpoint, iconURL: "/favicon.png", errorField: "bark_icon_url"},
		{name: "missing device key", barkURL: "https://bark.example/", iconURL: icon, errorField: "bark_url"},
		{name: "invalid endpoint", barkURL: endpoint + "?level=critical", iconURL: icon, errorField: "bark_url"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := settings
			input.BarkURL, input.BarkIconURL = tc.barkURL, tc.iconURL
			raw, err := json.Marshal(input)
			if err != nil {
				t.Fatal(err)
			}
			parsed, err := Parse(path, raw)
			if tc.errorField != "" {
				if err == nil || !strings.Contains(err.Error(), tc.errorField) || strings.Contains(err.Error(), "device-key") {
					t.Fatalf("expected an error for %s without the key, got %v", tc.errorField, err)
				}
				return
			}
			if err != nil || parsed.BarkURL != tc.wantURL || parsed.BarkIconURL != strings.TrimSpace(tc.iconURL) {
				t.Fatalf("configuration did not parse as expected: %v", err)
			}
		})
	}
}
