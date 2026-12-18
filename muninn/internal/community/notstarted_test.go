package community

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ravens-arma/ravens/muninn/internal/initcost"
)

func TestLasting(t *testing.T) {
	for reason, want := range map[string]bool{
		`failed: did not start: @"scripts/x.c,28": Can't find variable 'GraphDialog' (Can't compile "Game" script module!)`: true,
		"needs 633A4B76AD957093, which is not on the Workshop any more":                                                     true,
		"failed: did not start: Failed to fetch addon details from workshop API":                                            false,
		"failed: did not start: timed out after 20m":                                                                        false,
		"failed: download of 1.2 GB failed":                                                                                 false,
		"":                                                                                                                  false,
	} {
		if got := Lasting(reason); got != want {
			t.Errorf("Lasting(%q) = %v, want %v", reason, got, want)
		}
	}
}

func TestRecordNotStarted(t *testing.T) {
	r := &initcost.Report{Game: "1.9.0.42", Mods: []initcost.Mod{
		{GUID: "65E6D7D3997342D0", Name: "ACE Anvil", Version: "1.5.8", Skipped: "failed: did not start: Can't compile \"Game\" script module!"},
		{GUID: "6558D705A3495573", Skipped: "needs 633A4B76AD957093, which is not on the Workshop any more"},
		{GUID: "AAAAAAAAAAAAAAAA", Name: "Flaky", Version: "1.0", Skipped: "failed: did not start: Failed to fetch addon details from workshop API"},
		{GUID: "BBBBBBBBBBBBBBBB", Name: "Fine", Version: "2.0", Files: 3},
	}}
	version := func(guid string) (string, string) {
		if guid == "6558D705A3495573" {
			return "HLS Bundeswehr Faction", "1.0.3"
		}
		return "", ""
	}
	ns, added := RecordNotStarted(NotStarted{}, r, version, 53, "2026-12-16")
	if len(added) != 2 || len(ns.Mods) != 2 {
		t.Fatalf("added %+v", added)
	}
	if added[0].Reason != `did not start: Can't compile "Game" script module!` || added[1].Version != "1.0.3" || added[1].Name != "HLS Bundeswehr Faction" || added[1].Issue != 53 {
		t.Errorf("entries %+v", added)
	}
	// the same measurement again adds nothing
	if _, again := RecordNotStarted(ns, r, version, 56, "2026-12-17"); len(again) != 0 {
		t.Errorf("recorded twice: %+v", again)
	}
	path := filepath.Join(t.TempDir(), "not-started.json")
	if err := WriteNotStarted(path, ns); err != nil {
		t.Fatal(err)
	}
	back, err := ReadNotStarted(path)
	if err != nil || len(back.Mods) != 2 || back.Mods[0].Name != "ACE Anvil" {
		t.Fatalf("read back %+v, %v", back, err)
	}
	if missing, err := ReadNotStarted(filepath.Join(t.TempDir(), "none.json")); err != nil || len(missing.Mods) != 0 {
		t.Errorf("missing file: %+v, %v", missing, err)
	}
	skip := Skipper(back, nil, "1.9.0.42")
	if why := skip("65E6D7D3997342D0", "1.5.8"); !strings.Contains(why, "did not start on 1.9.0.42") {
		t.Errorf("not skipped: %q", why)
	}
	if why := skip("65E6D7D3997342D0", "1.5.9"); why != "" {
		t.Errorf("a new version is skipped: %q", why)
	}
	if why := Skipper(back, nil, "1.9.1.10")("65E6D7D3997342D0", "1.5.8"); why != "" {
		t.Errorf("a new game version is skipped: %q", why)
	}
}

func TestInReview(t *testing.T) {
	raw, _ := json.Marshal(initcost.Report{Tool: "muninn", Kind: "initcost", Game: "1.9.0.42",
		Mods: []initcost.Mod{{GUID: "69af0c354a786ed3", Name: "SFD", Version: "1.0.15"}}})
	body := "Measured by the workflow.\n\n### Measurement\n\n```" + Fence + "\n" + Encode(raw) + "\n```\n"
	issues, _ := json.Marshal([]map[string]any{{"number": 57, "body": body}, {"number": 60, "body": "no measurement"}})
	review, err := InReview(issues)
	if err != nil {
		t.Fatal(err)
	}
	why := Skipper(NotStarted{}, review, "1.9.0.42")("69AF0C354A786ED3", "1.0.15")
	if why != "measured, waiting for review in #57" {
		t.Errorf("got %q", why)
	}
}
