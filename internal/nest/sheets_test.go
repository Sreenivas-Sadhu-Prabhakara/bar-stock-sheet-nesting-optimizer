package nest

import (
	"math/rand"
	"strings"
	"testing"
	"time"
)

func mustSheets(t *testing.T, job SheetJob) SheetPlan {
	t.Helper()
	plan, err := SolveSheets(job)
	if err != nil {
		t.Fatal(err)
	}
	checkSheetPlan(t, job, plan)
	return plan
}

// checkSheetPlan asserts what must hold of any nest: every part inside the
// margin, no two parts closer than the gap, every piece cut or reported, the
// stock limits kept, and part costs adding up to the net cost exactly.
func checkSheetPlan(t *testing.T, job SheetJob, plan SheetPlan) {
	t.Helper()
	set := job.Settings
	sizes := map[string]Rect{}
	for _, p := range job.Parts {
		sizes[p.Name] = p
	}
	got := map[string]int{}
	used := map[string]int{}
	sheets := 0
	for _, lay := range plan.Layouts {
		var area int64
		for i, a := range lay.Placements {
			want := sizes[a.Part]
			if !((a.W == want.Width && a.H == want.Height && !a.Rotated) ||
				(want.Rotate && a.Rotated && a.W == want.Height && a.H == want.Width)) {
				t.Fatalf("%s placed as %dx%d rotated=%v", a.Part, a.W, a.H, a.Rotated)
			}
			if a.X < set.Margin || a.Y < set.Margin || a.X+a.W > lay.Width-set.Margin || a.Y+a.H > lay.Height-set.Margin {
				t.Fatalf("%s at %+v is outside the margin of %dx%d", a.Part, a, lay.Width, lay.Height)
			}
			for _, b := range lay.Placements[i+1:] {
				apart := a.X+a.W+set.Gap <= b.X || b.X+b.W+set.Gap <= a.X ||
					a.Y+a.H+set.Gap <= b.Y || b.Y+b.H+set.Gap <= a.Y
				if !apart {
					t.Fatalf("%+v and %+v are closer than the %d mm gap", a, b, set.Gap)
				}
			}
			area += int64(a.W) * int64(a.H)
			got[a.Part] += lay.Count
		}
		if area != lay.PartsArea {
			t.Fatalf("layout says %d mm² of parts, placements add to %d", lay.PartsArea, area)
		}
		if r := lay.Remnant; r != nil {
			for _, a := range lay.Placements {
				if !(r.X+r.W <= a.X || a.X+a.W <= r.X || r.Y+r.H <= a.Y || a.Y+a.H <= r.Y) {
					t.Fatalf("remnant %+v overlaps %+v", r, a)
				}
			}
		}
		used[lay.Stock] += lay.Count
		sheets += lay.Count
	}
	for _, u := range plan.Unplaced {
		got[u.Part] += u.Qty
	}
	for _, p := range job.Parts {
		if got[p.Name] != p.Qty {
			t.Fatalf("part %s: %d placed or reported, %d asked for", p.Name, got[p.Name], p.Qty)
		}
	}
	for _, st := range job.Stock {
		if st.Qty > 0 && used[st.Name] > st.Qty {
			t.Fatalf("stock %s: used %d of %d", st.Name, used[st.Name], st.Qty)
		}
	}
	if sheets != plan.Summary.Sheets {
		t.Fatalf("summary says %d sheets, layouts %d", plan.Summary.Sheets, sheets)
	}
	var total Money
	for _, c := range plan.PartCosts {
		total += c.Total
	}
	if total != plan.Summary.NetCost {
		t.Fatalf("part costs %s, net cost %s", total, plan.Summary.NetCost)
	}
	s := plan.Summary
	if s.PartsArea+s.RemnantArea+s.ScrapArea != s.SheetArea {
		t.Fatalf("summary does not account for the sheet area: %+v", s)
	}
}

func TestFourSquaresFillASheet(t *testing.T) {
	plan := mustSheets(t, SheetJob{
		Stock: []Sheet{{Name: "CR 1.2", Width: 1000, Height: 1000, Cost: 400000}},
		Parts: []Rect{{Name: "Plate", Width: 500, Height: 500, Qty: 4}},
	})
	if plan.Summary.Sheets != 1 || plan.Summary.YieldBP != 10000 {
		t.Fatalf("summary %+v", plan.Summary)
	}
	if plan.PartCosts[0].Each != 100000 {
		t.Errorf("each %s", plan.PartCosts[0].Each)
	}
}

func TestGapAndMarginAreRespected(t *testing.T) {
	job := SheetJob{
		Stock:    []Sheet{{Name: "S", Width: 1000, Height: 1000}},
		Parts:    []Rect{{Name: "Half", Width: 500, Height: 1000, Qty: 2}},
		Settings: SheetSettings{Gap: 2},
	}
	// 500 + 2 + 500 does not fit in 1000.
	if plan := mustSheets(t, job); plan.Summary.Sheets != 2 {
		t.Fatalf("sheets %d", plan.Summary.Sheets)
	}
	job.Stock[0].Width = 1002
	if plan := mustSheets(t, job); plan.Summary.Sheets != 1 {
		t.Fatalf("sheets %d", plan.Summary.Sheets)
	}
	// A 10 mm margin all round takes 20 mm off each direction.
	job = SheetJob{
		Stock:    []Sheet{{Name: "S", Width: 1020, Height: 520}},
		Parts:    []Rect{{Name: "P", Width: 500, Height: 500, Qty: 2}},
		Settings: SheetSettings{Margin: 10},
	}
	plan := mustSheets(t, job)
	if plan.Summary.Sheets != 1 || plan.Layouts[0].Placements[0].X != 10 {
		t.Fatalf("plan %+v", plan.Layouts)
	}
}

func TestRotationOnlyWhenAllowed(t *testing.T) {
	job := SheetJob{
		Stock: []Sheet{{Name: "Strip", Width: 200, Height: 1000}},
		Parts: []Rect{{Name: "Rail", Width: 900, Height: 100, Qty: 2, Rotate: true}},
	}
	plan := mustSheets(t, job)
	if plan.Summary.Sheets != 1 || !plan.Layouts[0].Placements[0].Rotated {
		t.Fatalf("plan %+v", plan)
	}
	job.Parts[0].Rotate = false
	plan = mustSheets(t, job)
	if len(plan.Unplaced) != 1 || !strings.Contains(plan.Unplaced[0].Reason, "rotation is off") {
		t.Fatalf("unplaced %+v", plan.Unplaced)
	}
}

func TestSheetRemnantCredit(t *testing.T) {
	plan := mustSheets(t, SheetJob{
		Stock:    []Sheet{{Name: "SS 304 2mm", Width: 1000, Height: 1000, Cost: 1000000}},
		Parts:    []Rect{{Name: "Panel", Width: 1000, Height: 400, Qty: 1}},
		Settings: SheetSettings{MinRemnant: 300},
	})
	lay := plan.Layouts[0]
	if lay.Remnant == nil || lay.Remnant.W*lay.Remnant.H != 600000 || lay.RemnantCredit != 600000 {
		t.Fatalf("layout %+v remnant %+v", lay, lay.Remnant)
	}
	if plan.Summary.NetCost != 400000 || plan.Summary.ScrapArea != 0 {
		t.Fatalf("summary %+v", plan.Summary)
	}
}

func TestPicksCheaperSheetForSmallLeftover(t *testing.T) {
	plan := mustSheets(t, SheetJob{
		Stock: []Sheet{
			{Name: "Full 2500x1250", Width: 2500, Height: 1250, Cost: 500000},
			{Name: "Half 1250x1250", Width: 1250, Height: 1250, Cost: 260000},
		},
		Parts: []Rect{{Name: "Bracket", Width: 600, Height: 600, Qty: 3}},
	})
	if plan.Summary.Sheets != 1 || plan.Layouts[0].Stock != "Half 1250x1250" {
		t.Fatalf("layouts %+v", plan.Layouts)
	}
}

func TestSheetStockLimit(t *testing.T) {
	plan := mustSheets(t, SheetJob{
		Stock: []Sheet{{Name: "Offcut", Width: 600, Height: 600, Qty: 1}},
		Parts: []Rect{{Name: "P", Width: 300, Height: 300, Qty: 6}, {Name: "Big", Width: 700, Height: 100, Qty: 1, Rotate: true}},
	})
	if plan.Summary.Sheets != 1 || plan.Summary.Pieces != 4 {
		t.Fatalf("summary %+v", plan.Summary)
	}
	reasons := map[string]string{}
	for _, u := range plan.Unplaced {
		reasons[u.Part] = u.Reason
	}
	if !strings.Contains(reasons["P"], "runs out") || !strings.Contains(reasons["Big"], "does not fit") {
		t.Fatalf("reasons %v", reasons)
	}
}

func TestIdenticalSheetsGroup(t *testing.T) {
	plan := mustSheets(t, SheetJob{
		Stock: []Sheet{{Name: "S", Width: 1000, Height: 1000}},
		Parts: []Rect{{Name: "Q", Width: 500, Height: 500, Qty: 12}},
	})
	if len(plan.Layouts) != 1 || plan.Layouts[0].Count != 3 {
		t.Fatalf("layouts %+v", plan.Layouts)
	}
}

func TestSheetValidation(t *testing.T) {
	bad := []SheetJob{
		{Parts: []Rect{{Name: "A", Width: 0, Height: 5, Qty: 1}}},
		{Stock: []Sheet{{Name: "S", Width: 100, Height: 100}}, Settings: SheetSettings{Margin: 50}},
		{Settings: SheetSettings{Gap: -1}},
		{Stock: []Sheet{{Name: "S", Width: 100, Height: 100}, {Name: "S", Width: 100, Height: 100}}},
	}
	for i, job := range bad {
		if _, err := SolveSheets(job); err == nil {
			t.Errorf("case %d accepted", i)
		}
	}
}

func TestRandomNestsAreSound(t *testing.T) {
	rng := rand.New(rand.NewSource(70))
	for trial := 0; trial < 60; trial++ {
		job := SheetJob{
			Stock: []Sheet{
				{Name: "A", Width: 800 + rng.Intn(2000), Height: 600 + rng.Intn(1000), Cost: Money(rng.Intn(900000)), Qty: rng.Intn(4)},
				{Name: "B", Width: 500 + rng.Intn(1000), Height: 500 + rng.Intn(1000), Cost: Money(rng.Intn(400000))},
			},
			Settings: SheetSettings{Gap: rng.Intn(6), Margin: rng.Intn(15), MinRemnant: rng.Intn(400)},
		}
		for p := 0; p < 1+rng.Intn(6); p++ {
			job.Parts = append(job.Parts, Rect{Name: string(rune('a' + p)), Width: 20 + rng.Intn(700), Height: 20 + rng.Intn(500),
				Qty: 1 + rng.Intn(12), Rotate: rng.Intn(2) == 0})
		}
		mustSheets(t, job)
	}
}

func TestBusyDayFinishesQuickly(t *testing.T) {
	job := SheetJob{
		Stock:    []Sheet{{Name: "2500x1250", Width: 2500, Height: 1250, Cost: 480000}, {Name: "2000x1000", Width: 2000, Height: 1000, Cost: 330000}},
		Settings: SheetSettings{Gap: 3, Margin: 10, MinRemnant: 200},
	}
	rng := rand.New(rand.NewSource(3))
	for p := 0; p < 25; p++ {
		job.Parts = append(job.Parts, Rect{Name: "p" + string(rune('a'+p)), Width: 40 + rng.Intn(600), Height: 40 + rng.Intn(400), Qty: 1 + rng.Intn(16), Rotate: true})
	}
	start := time.Now()
	plan := mustSheets(t, job)
	if d := time.Since(start); d > 10*time.Second {
		t.Errorf("took %s", d)
	}
	if plan.Summary.YieldBP < 7000 {
		t.Errorf("yield %s", PercentBP(plan.Summary.YieldBP))
	}
}
