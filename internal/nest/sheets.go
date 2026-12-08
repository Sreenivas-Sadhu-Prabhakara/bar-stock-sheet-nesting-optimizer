package nest

import (
	"fmt"
	"math/big"
	"sort"
)

// Gap arithmetic, the two-dimensional version of the kerf rule: every part is
// grown by the gap on its right and top edges, and the usable sheet by the
// same, so two parts placed edge to edge are exactly one gap apart and a part
// may still run right up to the margin.

// Placement is one part on a sheet. X and Y are measured in mm from the
// sheet's bottom-left corner, including the margin; W and H are as cut, after
// any rotation.
type Placement struct {
	Part    string `json:"part"`
	X       int    `json:"x"`
	Y       int    `json:"y"`
	W       int    `json:"w"`
	H       int    `json:"h"`
	Rotated bool   `json:"rotated"`
}

// Remnant is an uncut rectangle worth keeping, in sheet coordinates.
type Remnant struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"w"`
	H int `json:"h"`
}

// SheetLayout is one way of nesting a sheet, and how many sheets to cut that
// way.
type SheetLayout struct {
	Stock         string      `json:"stock"`
	Width         int         `json:"width"`
	Height        int         `json:"height"`
	Count         int         `json:"count"`
	CostEach      Money       `json:"costEach"`
	Placements    []Placement `json:"placements"`
	PartsArea     int64       `json:"partsArea"`
	Remnant       *Remnant    `json:"remnant,omitempty"`
	RemnantCredit Money       `json:"remnantCredit"`
	YieldBP       int         `json:"yieldBp"`
}

// SheetSummary totals a sheet plan.
type SheetSummary struct {
	Sheets        int   `json:"sheets"`
	Pieces        int   `json:"pieces"`
	SheetArea     int64 `json:"sheetArea"`
	PartsArea     int64 `json:"partsArea"`
	RemnantArea   int64 `json:"remnantArea"`
	ScrapArea     int64 `json:"scrapArea"`
	YieldBP       int   `json:"yieldBp"`
	WasteBP       int   `json:"wasteBp"`
	GrossCost     Money `json:"grossCost"`
	RemnantCredit Money `json:"remnantCredit"`
	NetCost       Money `json:"netCost"`
}

// SheetPlan is the sheet solver's answer.
type SheetPlan struct {
	Layouts   []SheetLayout `json:"layouts"`
	Summary   SheetSummary  `json:"summary"`
	PartCosts []PartCost    `json:"partCosts"`
	Stock     []StockUse    `json:"stock"`
	Unplaced  []Unplaced    `json:"unplaced"`
}

type rect struct{ x, y, w, h int }

func (r rect) contains(o rect) bool {
	return o.x >= r.x && o.y >= r.y && o.x+o.w <= r.x+r.w && o.y+o.h <= r.y+r.h
}

// heuristic picks where in the free space a part goes.
type heuristic int

const (
	shortSideFit heuristic = iota // leftover along the tighter side is smallest
	areaFit                       // smallest free rectangle that holds it
	bottomLeft                    // lowest, then leftmost
)

// maxRects is the maximal-rectangles bin: it keeps every maximal free
// rectangle, overlapping, so a part can be tried against all the space there
// is rather than against one arbitrary split of it.
type maxRects struct {
	free []rect
	used []rect
}

func newMaxRects(w, h int) *maxRects { return &maxRects{free: []rect{{0, 0, w, h}}} }

// find returns the best position for a w×h part, and a score where lower is
// better; ok is false if it fits nowhere.
func (m *maxRects) find(w, h int, how heuristic) (rect, [2]int, bool) {
	var best rect
	bestScore := [2]int{1<<62 - 1, 1<<62 - 1}
	found := false
	for _, f := range m.free {
		if f.w < w || f.h < h {
			continue
		}
		var sc [2]int
		dw, dh := f.w-w, f.h-h
		switch how {
		case shortSideFit:
			sc = [2]int{min(dw, dh), max(dw, dh)}
		case areaFit:
			sc = [2]int{f.w*f.h - w*h, min(dw, dh)}
		case bottomLeft:
			sc = [2]int{f.y + h, f.x}
		}
		if sc[0] < bestScore[0] || (sc[0] == bestScore[0] && sc[1] < bestScore[1]) {
			best, bestScore, found = rect{f.x, f.y, w, h}, sc, true
		}
	}
	return best, bestScore, found
}

// place cuts r out of every free rectangle it overlaps, keeping the maximal
// pieces, and drops any free rectangle another one contains.
func (m *maxRects) place(r rect) {
	var next []rect
	for _, f := range m.free {
		if r.x >= f.x+f.w || r.x+r.w <= f.x || r.y >= f.y+f.h || r.y+r.h <= f.y {
			next = append(next, f)
			continue
		}
		if r.x > f.x {
			next = append(next, rect{f.x, f.y, r.x - f.x, f.h})
		}
		if r.x+r.w < f.x+f.w {
			next = append(next, rect{r.x + r.w, f.y, f.x + f.w - r.x - r.w, f.h})
		}
		if r.y > f.y {
			next = append(next, rect{f.x, f.y, f.w, r.y - f.y})
		}
		if r.y+r.h < f.y+f.h {
			next = append(next, rect{f.x, r.y + r.h, f.w, f.y + f.h - r.y - r.h})
		}
	}
	// Prune: a free rectangle inside another adds nothing.
	keep := make([]rect, 0, len(next))
	for i, a := range next {
		inside := false
		for j, b := range next {
			if i != j && b.contains(a) && (a != b || j < i) {
				inside = true
				break
			}
		}
		if !inside {
			keep = append(keep, a)
		}
	}
	m.free = keep
	m.used = append(m.used, r)
}

type sheetSolver struct {
	job   SheetJob
	sw    []int // usable width + gap, per stock
	sh    []int // usable height + gap
	parts []Rect
}

// fill nests as many of the remaining pieces as it can on one sheet of stock
// si, in the given order, and returns what it placed.
func (s *sheetSolver) fill(si int, order []int, left []int, how heuristic) ([]Placement, []int, int64, *maxRects) {
	g := s.job.Settings.Gap
	m := newMaxRects(s.sw[si], s.sh[si])
	took := make([]int, len(s.parts))
	var out []Placement
	var area int64
	for _, pi := range order {
		p := s.parts[pi]
		for took[pi] < left[pi] {
			r, sc, ok := m.find(p.Width+g, p.Height+g, how)
			rotated := false
			if p.Rotate && p.Width != p.Height {
				if r2, sc2, ok2 := m.find(p.Height+g, p.Width+g, how); ok2 && (!ok || sc2[0] < sc[0] || (sc2[0] == sc[0] && sc2[1] < sc[1])) {
					r, ok, rotated = r2, true, true
				}
			}
			if !ok {
				break
			}
			m.place(r)
			took[pi]++
			area += int64(p.Width) * int64(p.Height)
			out = append(out, Placement{Part: p.Name, X: r.x + s.job.Settings.Margin, Y: r.y + s.job.Settings.Margin,
				W: r.w - g, H: r.h - g, Rotated: rotated})
		}
	}
	return out, took, area, m
}

// SolveSheets nests the sheet job. Sheet by sheet, it tries every stock size
// still on hand against several part orders and placement rules, and keeps the
// sheet that buys the most part area for its price. Then it moves on to the
// next sheet with what is left.
func SolveSheets(job SheetJob) (SheetPlan, error) {
	if err := job.Validate(); err != nil {
		return SheetPlan{}, err
	}
	set := job.Settings
	s := sheetSolver{job: job, parts: job.Parts}
	for _, st := range job.Stock {
		s.sw = append(s.sw, st.Width-2*set.Margin+set.Gap)
		s.sh = append(s.sh, st.Height-2*set.Margin+set.Gap)
	}
	left := make([]int, len(job.Parts))
	for i, p := range job.Parts {
		left[i] = p.Qty
	}
	avail := make([]int, len(job.Stock))
	for i, st := range job.Stock {
		avail[i] = st.Qty
		if st.Qty == 0 {
			avail[i] = -1
		}
	}

	orders := s.orders()
	type sheet struct {
		stock      int
		placements []Placement
		area       int64
		remnant    *Remnant
	}
	var sheets []sheet
	for {
		var best *sheet
		var bestTook []int
		for si, st := range job.Stock {
			if avail[si] == 0 {
				continue
			}
			for _, order := range orders {
				for _, how := range []heuristic{shortSideFit, areaFit, bottomLeft} {
					pl, took, area, m := s.fill(si, order, left, how)
					if area == 0 {
						continue
					}
					cand := sheet{stock: si, placements: pl, area: area}
					// Price per mm² of parts, cross-multiplied; then the
					// larger kept remnant; then the denser sheet.
					better := best == nil
					if !better {
						switch c := crossCompare(st.Cost, best.area, job.Stock[best.stock].Cost, area); {
						case c != 0:
							better = c < 0
						case area != best.area:
							better = area > best.area
						}
					}
					if better {
						cand.remnant = s.remnant(si, m)
						best, bestTook = &cand, took
					}
				}
			}
		}
		if best == nil {
			break
		}
		for pi, t := range bestTook {
			left[pi] -= t
		}
		if avail[best.stock] > 0 {
			avail[best.stock]--
		}
		sheets = append(sheets, *best)
	}

	plan := SheetPlan{Layouts: []SheetLayout{}, PartCosts: []PartCost{}, Stock: []StockUse{}, Unplaced: []Unplaced{}}
	partIndex := map[string]int{}
	for i, p := range job.Parts {
		partIndex[p.Name] = i
	}
	totals := make([]Money, len(job.Parts))
	placed := make([]int, len(job.Parts))
	used := make([]int, len(job.Stock))
	sum := &plan.Summary
	layoutAt := map[string]int{}
	for _, sh := range sheets {
		st := job.Stock[sh.stock]
		key := fmt.Sprint(sh.stock, sh.placements)
		if li, ok := layoutAt[key]; ok {
			plan.Layouts[li].Count++
		} else {
			lay := SheetLayout{Stock: st.Name, Width: st.Width, Height: st.Height, Count: 1, CostEach: st.Cost,
				Placements: sh.placements, PartsArea: sh.area, Remnant: sh.remnant}
			sheetArea := int64(st.Width) * int64(st.Height)
			if sh.remnant != nil {
				lay.RemnantCredit = MulDiv(st.Cost, int64(sh.remnant.W)*int64(sh.remnant.H), sheetArea)
			}
			lay.YieldBP = basisPoints(sh.area, sheetArea)
			layoutAt[key] = len(plan.Layouts)
			plan.Layouts = append(plan.Layouts, lay)
		}
		lay := plan.Layouts[layoutAt[key]]

		weights := make([]int64, len(sh.placements))
		for k, p := range sh.placements {
			weights[k] = int64(p.W) * int64(p.H)
		}
		shares, err := Allocate(st.Cost-lay.RemnantCredit, weights)
		if err != nil {
			return SheetPlan{}, err
		}
		for k, p := range sh.placements {
			pi := partIndex[p.Part]
			totals[pi] += shares[k]
			placed[pi]++
		}
		sheetArea := int64(st.Width) * int64(st.Height)
		sum.Sheets++
		sum.Pieces += len(sh.placements)
		sum.SheetArea += sheetArea
		sum.PartsArea += sh.area
		if sh.remnant != nil {
			sum.RemnantArea += int64(sh.remnant.W) * int64(sh.remnant.H)
		}
		sum.GrossCost += st.Cost
		sum.RemnantCredit += lay.RemnantCredit
		used[sh.stock]++
	}
	sum.ScrapArea = sum.SheetArea - sum.PartsArea - sum.RemnantArea
	sum.NetCost = sum.GrossCost - sum.RemnantCredit
	sum.YieldBP = basisPoints(sum.PartsArea, sum.SheetArea)
	sum.WasteBP = basisPoints(sum.ScrapArea, sum.SheetArea)
	sort.SliceStable(plan.Layouts, func(a, b int) bool { return plan.Layouts[a].Count > plan.Layouts[b].Count })

	for pi, p := range job.Parts {
		if placed[pi] > 0 {
			plan.PartCosts = append(plan.PartCosts, PartCost{Part: p.Name, Placed: placed[pi], Total: totals[pi],
				Each: MulDiv(totals[pi], 1, int64(placed[pi]))})
		}
		if left[pi] > 0 {
			plan.Unplaced = append(plan.Unplaced, Unplaced{Part: p.Name, Qty: left[pi], Reason: s.whyNot(pi)})
		}
	}
	for si, st := range job.Stock {
		plan.Stock = append(plan.Stock, StockUse{Stock: st.Name, Used: used[si], Available: st.Qty})
	}
	return plan, nil
}

// orders are the part sequences each sheet is tried with: biggest area first,
// longest side first, widest first and tallest first. Each works best on a
// different mix of parts and none dominates.
func (s *sheetSolver) orders() [][]int {
	keys := []func(p Rect) [2]int{
		func(p Rect) [2]int { return [2]int{p.Width * p.Height, max(p.Width, p.Height)} },
		func(p Rect) [2]int { return [2]int{max(p.Width, p.Height), min(p.Width, p.Height)} },
		func(p Rect) [2]int { return [2]int{p.Width, p.Height} },
		func(p Rect) [2]int { return [2]int{p.Height, p.Width} },
	}
	var out [][]int
	for _, key := range keys {
		o := make([]int, len(s.parts))
		for i := range o {
			o[i] = i
		}
		sort.SliceStable(o, func(a, b int) bool {
			ka, kb := key(s.parts[o[a]]), key(s.parts[o[b]])
			if ka[0] != kb[0] {
				return ka[0] > kb[0]
			}
			return ka[1] > kb[1]
		})
		out = append(out, o)
	}
	return out
}

// remnant picks the largest free rectangle left on a sheet whose shorter side
// reaches the shop's threshold. It is measured in real millimetres: the gap
// added for spacing is taken back off.
func (s *sheetSolver) remnant(si int, m *maxRects) *Remnant {
	min := s.job.Settings.MinRemnant
	if min <= 0 {
		return nil
	}
	g := s.job.Settings.Gap
	var best *Remnant
	for _, f := range m.free {
		w, h := f.w-g, f.h-g
		if w < min || h < min {
			continue
		}
		if best == nil || int64(w)*int64(h) > int64(best.W)*int64(best.H) {
			best = &Remnant{X: f.x + s.job.Settings.Margin, Y: f.y + s.job.Settings.Margin, W: w, H: h}
		}
	}
	return best
}

func (s *sheetSolver) whyNot(pi int) string {
	p := s.parts[pi]
	g := s.job.Settings.Gap
	if len(s.job.Stock) == 0 {
		return "no sheet stock is listed"
	}
	for si := range s.job.Stock {
		if (p.Width+g <= s.sw[si] && p.Height+g <= s.sh[si]) ||
			(p.Rotate && p.Height+g <= s.sw[si] && p.Width+g <= s.sh[si]) {
			return "the stock runs out of sheets it fits on"
		}
	}
	if !p.Rotate {
		return "does not fit on any sheet inside the margin (rotation is off for this part)"
	}
	return "does not fit on any sheet inside the margin"
}

// crossCompare compares a×x with b×y exactly: the price-per-area test a/y
// against b/x without dividing.
func crossCompare(a Money, x int64, b Money, y int64) int {
	l := new(big.Int).Mul(big.NewInt(int64(a)), big.NewInt(x))
	r := new(big.Int).Mul(big.NewInt(int64(b)), big.NewInt(y))
	return l.Cmp(r)
}
