package nest

import "testing"

// The worked example's figures are quoted in docs/index.html and the README;
// this pins them so the docs cannot drift from what the tool does.
func TestWorkedExampleMatchesTheDocs(t *testing.T) {
	job := ExampleJob()
	if err := job.Validate(); err != nil {
		t.Fatal(err)
	}
	bars := mustBars(t, job.Bars)
	if s := bars.Summary; s.Bars != 6 || s.YieldBP != 9715 || s.NetCost != 696000 {
		t.Fatalf("bar summary %+v", s)
	}
	wantBars := map[string]Money{"Gate stile": 45846, "Gate rail": 28145, "Picket": 23630, "Diagonal brace": 15046}
	for _, c := range bars.PartCosts {
		if wantBars[c.Part] != c.Each {
			t.Errorf("%s each %s", c.Part, c.Each)
		}
	}
	if bars.Stock[1].Used != 2 {
		t.Errorf("remnants used %d", bars.Stock[1].Used)
	}

	sheets := mustSheets(t, job.Sheets)
	if s := sheets.Summary; s.Sheets != 2 || s.YieldBP != 8192 || s.NetCost != 678380 || s.RemnantCredit != 51620 {
		t.Fatalf("sheet summary %+v", s)
	}
	wantSheets := map[string]Money{"Base plate": 11130, "Gusset": 4511, "Side panel": 67854, "Cover": 40210}
	for _, c := range sheets.PartCosts {
		if wantSheets[c.Part] != c.Each {
			t.Errorf("%s each %s", c.Part, c.Each)
		}
	}
}
