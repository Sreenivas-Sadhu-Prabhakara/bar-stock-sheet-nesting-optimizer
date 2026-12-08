package nest

import (
	"math/rand"
	"strings"
	"testing"
)

func mustBars(t *testing.T, job BarJob) BarPlan {
	t.Helper()
	plan, err := SolveBars(job)
	if err != nil {
		t.Fatal(err)
	}
	checkBarPlan(t, job, plan)
	return plan
}

// checkBarPlan asserts what must hold of any plan: no bar holds more than it
// can, every piece is either cut or reported, the stock limits hold, and the
// part costs add up to the net cost to the minor unit.
func checkBarPlan(t *testing.T, job BarJob, plan BarPlan) {
	t.Helper()
	set := job.Settings
	cut := map[string]int{}
	used := map[string]int{}
	var pieces, bars int
	for _, p := range plan.Patterns {
		usable := p.StockLength - set.Trim
		total := 0
		end := 0
		for k, c := range p.Cuts {
			total += c.Length
			cut[c.Part] += p.Count
			if c.Offset < end {
				t.Fatalf("pattern %+v: cut %d overlaps the one before", p, k)
			}
			end = c.Offset + c.Length + set.Kerf
		}
		if total+(len(p.Cuts)-1)*set.Kerf > usable {
			t.Fatalf("pattern on %s holds %d mm of parts plus kerf in %d mm", p.Stock, total, usable)
		}
		if p.PartsLength+p.KerfLoss+p.Offcut+p.Trim != p.StockLength {
			t.Fatalf("pattern does not account for its bar: %+v", p)
		}
		pieces += len(p.Cuts) * p.Count
		bars += p.Count
		used[p.Stock] += p.Count
	}
	for _, u := range plan.Unplaced {
		cut[u.Part] += u.Qty
	}
	for _, part := range job.Parts {
		if cut[part.Name] != part.Qty {
			t.Fatalf("part %s: %d cut or reported, %d asked for", part.Name, cut[part.Name], part.Qty)
		}
	}
	for _, st := range job.Stock {
		if st.Qty > 0 && used[st.Name] > st.Qty {
			t.Fatalf("stock %s: used %d of %d", st.Name, used[st.Name], st.Qty)
		}
	}
	if pieces != plan.Summary.Pieces || bars != plan.Summary.Bars {
		t.Fatalf("summary counts %d pieces on %d bars, patterns say %d on %d", plan.Summary.Pieces, plan.Summary.Bars, pieces, bars)
	}
	var costs Money
	for _, c := range plan.PartCosts {
		costs += c.Total
	}
	if costs != plan.Summary.NetCost {
		t.Fatalf("part costs add to %s, net cost is %s", costs, plan.Summary.NetCost)
	}
	s := plan.Summary
	if s.PartsLength+s.TrimLoss+s.KerfLoss+s.RemnantLength+s.ScrapLength != s.StockLength {
		t.Fatalf("summary does not account for the stock: %+v", s)
	}
}

func TestFillBarFindsExactFill(t *testing.T) {
	// 1000 = 450 + 300 + 250, which first-fit-decreasing on 450,400,300,250
	// misses (450+400 leaves 150).
	counts, fill := fillBar(1000, []int{450, 400, 300, 250}, []int{1, 1, 1, 1})
	if fill != 1000 {
		t.Fatalf("fill %d, want 1000", fill)
	}
	if counts[0] != 1 || counts[1] != 0 || counts[2] != 1 || counts[3] != 1 {
		t.Errorf("counts %v", counts)
	}
	// Respects the quantity limit.
	counts, fill = fillBar(1000, []int{300}, []int{2})
	if fill != 600 || counts[0] != 2 {
		t.Errorf("got %v %d", counts, fill)
	}
	// Nothing fits.
	_, fill = fillBar(100, []int{300}, []int{5})
	if fill != 0 {
		t.Errorf("fill %d", fill)
	}
}

func TestExactFillNoKerf(t *testing.T) {
	plan := mustBars(t, BarJob{
		Stock: []Bar{{Name: "MS flat 50x6", Length: 6000, Cost: 120000}},
		Parts: []Piece{{Name: "A", Length: 3000, Qty: 4}},
	})
	s := plan.Summary
	if s.Bars != 2 || s.YieldBP != 10000 || s.ScrapLength != 0 || s.LowerBoundBars != 2 {
		t.Fatalf("summary %+v", s)
	}
	if len(plan.Patterns) != 1 || plan.Patterns[0].Count != 2 {
		t.Fatalf("expected one pattern cut twice, got %+v", plan.Patterns)
	}
	if plan.PartCosts[0].Each != 60000 || plan.PartCosts[0].Total != 240000 {
		t.Errorf("part cost %+v", plan.PartCosts[0])
	}
}

func TestKerfIsCountedPerCut(t *testing.T) {
	// Two 3000 mm pieces need 6003 mm with a 3 mm kerf, so they cannot share
	// a 6000 mm bar.
	plan := mustBars(t, BarJob{
		Stock:    []Bar{{Name: "Pipe", Length: 6000}},
		Parts:    []Piece{{Name: "A", Length: 3000, Qty: 2}},
		Settings: BarSettings{Kerf: 3},
	})
	if plan.Summary.Bars != 2 {
		t.Fatalf("bars %d", plan.Summary.Bars)
	}
	// Two 2998 mm pieces fit: one cut between them, and the 1 mm left after
	// the second is less than a kerf, so the last cut eats it.
	plan = mustBars(t, BarJob{
		Stock:    []Bar{{Name: "Pipe", Length: 6000}},
		Parts:    []Piece{{Name: "A", Length: 2998, Qty: 2}},
		Settings: BarSettings{Kerf: 3},
	})
	p := plan.Patterns[0]
	if plan.Summary.Bars != 1 || p.KerfLoss != 4 || p.Offcut != 0 {
		t.Fatalf("pattern %+v", p)
	}
	if p.Cuts[1].Offset != 3001 {
		t.Errorf("second piece starts at %d, want 3001", p.Cuts[1].Offset)
	}
	// Exact fill with a kerf: 2 × 2998.5 is not whole, so 3 × 1998 + 2 × 3 = 6000.
	plan = mustBars(t, BarJob{
		Stock:    []Bar{{Name: "Pipe", Length: 6000}},
		Parts:    []Piece{{Name: "A", Length: 1998, Qty: 3}},
		Settings: BarSettings{Kerf: 3},
	})
	if p := plan.Patterns[0]; plan.Summary.Bars != 1 || p.KerfLoss != 6 || p.Offcut != 0 {
		t.Fatalf("pattern %+v", p)
	}
}

func TestTrimComesOffEveryBar(t *testing.T) {
	plan := mustBars(t, BarJob{
		Stock:    []Bar{{Name: "Rod", Length: 1000}},
		Parts:    []Piece{{Name: "A", Length: 500, Qty: 2}},
		Settings: BarSettings{Trim: 10},
	})
	if plan.Summary.Bars != 2 || plan.Summary.TrimLoss != 20 {
		t.Fatalf("summary %+v", plan.Summary)
	}
	if plan.Patterns[0].Cuts[0].Offset != 10 {
		t.Errorf("first cut at %d", plan.Patterns[0].Cuts[0].Offset)
	}
}

func TestRemnantIsCreditedNotCharged(t *testing.T) {
	job := BarJob{
		Stock:    []Bar{{Name: "SS rod", Length: 6000, Cost: 600000}},
		Parts:    []Piece{{Name: "Shaft", Length: 4000, Qty: 1}},
		Settings: BarSettings{MinRemnant: 1000},
	}
	plan := mustBars(t, job)
	p := plan.Patterns[0]
	if !p.Remnant || p.Offcut != 2000 || p.RemnantCredit != 200000 {
		t.Fatalf("pattern %+v", p)
	}
	if plan.Summary.NetCost != 400000 || plan.PartCosts[0].Each != 400000 {
		t.Fatalf("net %s each %s", plan.Summary.NetCost, plan.PartCosts[0].Each)
	}
	if plan.Summary.WasteBP != 0 || plan.Summary.RemnantLength != 2000 {
		t.Errorf("summary %+v", plan.Summary)
	}
	// Below the threshold the offcut is scrap and the shaft carries the
	// whole bar.
	job.Settings.MinRemnant = 2500
	plan = mustBars(t, job)
	if plan.Patterns[0].Remnant || plan.Summary.NetCost != 600000 || plan.Summary.ScrapLength != 2000 {
		t.Fatalf("summary %+v", plan.Summary)
	}
}

func TestBeatsFirstFitDecreasing(t *testing.T) {
	// FFD puts 450+400 on the first bar and needs three; two bars of
	// 450+300+250 and 400+350+250 fill exactly.
	plan := mustBars(t, BarJob{
		Stock: []Bar{{Name: "Angle 40", Length: 1000}},
		Parts: []Piece{
			{Name: "A", Length: 450, Qty: 1},
			{Name: "B", Length: 400, Qty: 1},
			{Name: "C", Length: 350, Qty: 1},
			{Name: "D", Length: 300, Qty: 1},
			{Name: "E", Length: 250, Qty: 2},
		},
	})
	if plan.Summary.Bars != 2 || plan.Summary.LowerBoundBars != 2 {
		t.Fatalf("bars %d (method %s)", plan.Summary.Bars, plan.Method)
	}
}

func TestChoosesCheaperStockPerMetre(t *testing.T) {
	plan := mustBars(t, BarJob{
		Stock: []Bar{
			{Name: "6 m", Length: 6000, Cost: 60000},  // 10.00 a metre
			{Name: "3 m", Length: 3000, Cost: 36000},  // 12.00 a metre
			{Name: "2 m", Length: 2000, Cost: 100000}, // dear
		},
		Parts: []Piece{{Name: "A", Length: 1000, Qty: 12}},
	})
	if plan.Summary.Bars != 2 || plan.Summary.GrossCost != 120000 {
		t.Fatalf("summary %+v patterns %+v", plan.Summary, plan.Patterns)
	}
	if plan.Summary.LowerBoundBars != 0 {
		t.Error("lower bound is only stated for a single stock length")
	}
	// A short leftover job goes on the shorter bar when that is cheaper
	// outright.
	plan = mustBars(t, BarJob{
		Stock: []Bar{
			{Name: "6 m", Length: 6000, Cost: 60000},
			{Name: "3 m", Length: 3000, Cost: 36000},
		},
		Parts: []Piece{{Name: "A", Length: 1000, Qty: 9}},
	})
	if plan.Summary.GrossCost != 60000+36000 {
		t.Fatalf("gross %s, patterns %+v", plan.Summary.GrossCost, plan.Patterns)
	}
}

func TestRackRunsOut(t *testing.T) {
	plan := mustBars(t, BarJob{
		Stock: []Bar{{Name: "Hex 22", Length: 3000, Qty: 1}},
		Parts: []Piece{{Name: "Nut blank", Length: 1000, Qty: 5}, {Name: "Too long", Length: 3500, Qty: 1}},
	})
	if plan.Summary.Bars != 1 || plan.Summary.Pieces != 3 {
		t.Fatalf("summary %+v", plan.Summary)
	}
	reasons := map[string]Unplaced{}
	for _, u := range plan.Unplaced {
		reasons[u.Part] = u
	}
	if u := reasons["Nut blank"]; u.Qty != 2 || !strings.Contains(u.Reason, "runs out") {
		t.Errorf("nut blank: %+v", u)
	}
	if u := reasons["Too long"]; u.Qty != 1 || !strings.Contains(u.Reason, "longer than the longest") {
		t.Errorf("too long: %+v", u)
	}
	if plan.Stock[0].Used != 1 || plan.Stock[0].Available != 1 {
		t.Errorf("stock %+v", plan.Stock)
	}
}

func TestNoStockReported(t *testing.T) {
	plan := mustBars(t, BarJob{Parts: []Piece{{Name: "A", Length: 10, Qty: 1}}})
	if len(plan.Unplaced) != 1 || plan.Unplaced[0].Reason != "no bar stock is listed" {
		t.Fatalf("%+v", plan.Unplaced)
	}
}

func TestBarValidation(t *testing.T) {
	bad := []BarJob{
		{Parts: []Piece{{Name: "", Length: 10, Qty: 1}}},
		{Parts: []Piece{{Name: "A", Length: 0, Qty: 1}}},
		{Parts: []Piece{{Name: "A", Length: 10, Qty: 0}}},
		{Parts: []Piece{{Name: "A", Length: 10, Qty: 1}, {Name: "A", Length: 20, Qty: 1}}},
		{Stock: []Bar{{Name: "S", Length: 10, Cost: -1}}},
		{Stock: []Bar{{Name: "S", Length: 10, Qty: -1}}},
		{Settings: BarSettings{Kerf: 51}},
		{Settings: BarSettings{Trim: -1}},
		{Parts: []Piece{{Name: "A", Length: 10, Qty: MaxQty}, {Name: "B", Length: 10, Qty: MaxQty}, {Name: "C", Length: 10, Qty: 1}}},
	}
	for i, job := range bad {
		if _, err := SolveBars(job); err == nil {
			t.Errorf("case %d accepted", i)
		}
	}
}

// bruteForceBins is the true minimum number of bins for small instances.
func bruteForceBins(capacity int, items []int) int {
	best := len(items)
	bins := make([]int, 0, len(items))
	var place func(i int)
	place = func(i int) {
		if len(bins) >= best {
			return
		}
		if i == len(items) {
			best = len(bins)
			return
		}
		seen := map[int]bool{}
		for b := range bins {
			if bins[b]+items[i] <= capacity && !seen[bins[b]] {
				seen[bins[b]] = true
				bins[b] += items[i]
				place(i + 1)
				bins[b] -= items[i]
			}
		}
		bins = append(bins, items[i])
		place(i + 1)
		bins = bins[:len(bins)-1]
	}
	place(0)
	return best
}

func TestRandomJobsAreSoundAndNearOptimal(t *testing.T) {
	rng := rand.New(rand.NewSource(70))
	worse := 0
	for trial := 0; trial < 150; trial++ {
		kerf := rng.Intn(4)
		job := BarJob{
			Stock:    []Bar{{Name: "Bar", Length: 1000 + rng.Intn(5000), Cost: Money(rng.Intn(500000))}},
			Settings: BarSettings{Kerf: kerf, Trim: rng.Intn(20), MinRemnant: rng.Intn(800)},
		}
		var items []int
		for p := 0; p < 1+rng.Intn(5); p++ {
			length := 100 + rng.Intn(job.Stock[0].Length-job.Settings.Trim-100)
			qty := 1 + rng.Intn(3)
			job.Parts = append(job.Parts, Piece{Name: string(rune('A' + p)), Length: length, Qty: qty})
			for range qty {
				items = append(items, length+kerf)
			}
		}
		plan := mustBars(t, job)
		if len(plan.Unplaced) != 0 {
			t.Fatalf("trial %d: unlimited stock left pieces unplaced: %+v", trial, plan.Unplaced)
		}
		opt := bruteForceBins(job.Stock[0].Length-job.Settings.Trim+kerf, items)
		if plan.Summary.Bars < opt {
			t.Fatalf("trial %d: %d bars beats the proven minimum %d — the checker is wrong", trial, plan.Summary.Bars, opt)
		}
		if plan.Summary.Bars > opt {
			worse++
			if plan.Summary.Bars > opt+1 {
				t.Fatalf("trial %d: %d bars, optimum %d", trial, plan.Summary.Bars, opt)
			}
		}
	}
	// A heuristic, not a proof: it should hit the optimum almost always.
	// The docs say the plan matched the proven minimum on all 150; keep it so.
	if worse > 0 {
		t.Errorf("missed the optimum on %d of 150 small jobs", worse)
	}
}

func TestLargeJobFinishes(t *testing.T) {
	job := BarJob{
		Stock:    []Bar{{Name: "12 m", Length: 12000, Cost: 250000}, {Name: "6 m", Length: 6000, Cost: 130000}},
		Settings: BarSettings{Kerf: 3, Trim: 5, MinRemnant: 500},
	}
	rng := rand.New(rand.NewSource(1))
	for p := 0; p < 60; p++ {
		job.Parts = append(job.Parts, Piece{Name: "P" + string(rune('A'+p%26)) + string(rune('a'+p/26)), Length: 200 + rng.Intn(3000), Qty: 1 + rng.Intn(40)})
	}
	plan := mustBars(t, job)
	if plan.Summary.YieldBP < 9000 {
		t.Errorf("yield %s on a large mixed job", PercentBP(plan.Summary.YieldBP))
	}
	if !strings.Contains(plan.Describe(), "bars, yield") {
		t.Errorf("describe %q", plan.Describe())
	}
}
