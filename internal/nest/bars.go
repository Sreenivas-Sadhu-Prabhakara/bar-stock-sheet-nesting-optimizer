package nest

import (
	"fmt"
	"sort"
	"strings"
)

// Kerf arithmetic. A bar of usable length L cut into n pieces needs n cuts,
// unless the pieces fill it exactly, when the last piece ends at the end of the
// bar and n−1 cuts do. Giving every piece a weight of its length plus one kerf,
// and the bar a capacity of L plus one kerf, makes "fits" exactly right in
// both cases with one comparison.

// Cut is one piece on a bar, from Offset to Offset+Length along it.
type Cut struct {
	Part   string `json:"part"`
	Length int    `json:"length"`
	Offset int    `json:"offset"`
}

// BarPattern is one way of cutting a bar, and how many bars to cut that way.
type BarPattern struct {
	Stock         string `json:"stock"`
	StockLength   int    `json:"stockLength"`
	Count         int    `json:"count"`
	CostEach      Money  `json:"costEach"`
	Cuts          []Cut  `json:"cuts"`
	PartsLength   int    `json:"partsLength"`
	Trim          int    `json:"trim"`
	KerfLoss      int    `json:"kerfLoss"`
	Offcut        int    `json:"offcut"`
	Remnant       bool   `json:"remnant"` // the offcut goes back in the rack
	RemnantCredit Money  `json:"remnantCredit"`
	YieldBP       int    `json:"yieldBp"` // parts length ÷ bar length, basis points
}

// BarSummary totals a bar plan.
type BarSummary struct {
	Bars           int   `json:"bars"`
	Pieces         int   `json:"pieces"`
	StockLength    int64 `json:"stockLength"`
	PartsLength    int64 `json:"partsLength"`
	TrimLoss       int64 `json:"trimLoss"`
	KerfLoss       int64 `json:"kerfLoss"`
	RemnantLength  int64 `json:"remnantLength"`
	ScrapLength    int64 `json:"scrapLength"` // offcuts too short to keep
	YieldBP        int   `json:"yieldBp"`     // parts ÷ stock
	WasteBP        int   `json:"wasteBp"`     // (trim + kerf + scrap) ÷ stock; remnants are not waste
	GrossCost      Money `json:"grossCost"`
	RemnantCredit  Money `json:"remnantCredit"`
	NetCost        Money `json:"netCost"`
	LowerBoundBars int   `json:"lowerBoundBars"` // fewest bars any plan could use; only for a single stock length
}

// BarPlan is the solver's answer.
type BarPlan struct {
	Method    string       `json:"method"`
	Patterns  []BarPattern `json:"patterns"`
	Summary   BarSummary   `json:"summary"`
	PartCosts []PartCost   `json:"partCosts"`
	Stock     []StockUse   `json:"stock"`
	Unplaced  []Unplaced   `json:"unplaced"`
}

// barUse is one bar in a working solution: which stock, which part indices.
type barUse struct {
	stock  int
	pieces []int
}

type barSolver struct {
	job    BarJob
	cap    []int // per stock: usable length + kerf
	weight []int // per part: length + kerf
}

// SolveBars lays out the bar job. It runs three independent strategies and
// keeps the plan that cuts the most pieces, then costs the least net of
// remnant credit, then uses the fewest bars, then leaves the least scrap.
func SolveBars(job BarJob) (BarPlan, error) {
	if err := job.Validate(); err != nil {
		return BarPlan{}, err
	}
	s := barSolver{job: job}
	for _, st := range job.Stock {
		s.cap = append(s.cap, st.Length-job.Settings.Trim+job.Settings.Kerf)
	}
	for _, p := range job.Parts {
		s.weight = append(s.weight, p.Length+job.Settings.Kerf)
	}

	strategies := []struct {
		name string
		run  func() ([]barUse, []int)
	}{
		{"best-fill patterns", s.patterns},
		{"first fit decreasing", func() ([]barUse, []int) { return s.decreasing(false) }},
		{"best fit decreasing", func() ([]barUse, []int) { return s.decreasing(true) }},
	}
	var best BarPlan
	for i, st := range strategies {
		uses, left := st.run()
		plan, err := s.plan(st.name, uses, left)
		if err != nil {
			return BarPlan{}, err
		}
		if i == 0 || betterBar(plan, best) {
			best = plan
		}
	}
	return best, nil
}

func betterBar(a, b BarPlan) bool {
	ua, ub := unplacedQty(a.Unplaced), unplacedQty(b.Unplaced)
	if ua != ub {
		return ua < ub
	}
	if a.Summary.NetCost != b.Summary.NetCost {
		return a.Summary.NetCost < b.Summary.NetCost
	}
	if a.Summary.Bars != b.Summary.Bars {
		return a.Summary.Bars < b.Summary.Bars
	}
	return a.Summary.ScrapLength < b.Summary.ScrapLength
}

func unplacedQty(u []Unplaced) int {
	n := 0
	for _, x := range u {
		n += x.Qty
	}
	return n
}

func (s *barSolver) remaining() []int {
	left := make([]int, len(s.job.Parts))
	for i, p := range s.job.Parts {
		left[i] = p.Qty
	}
	return left
}

func (s *barSolver) available() []int {
	avail := make([]int, len(s.job.Stock))
	for i, st := range s.job.Stock {
		avail[i] = st.Qty
		if st.Qty == 0 {
			avail[i] = -1 // unlimited
		}
	}
	return avail
}

// patterns is the sequential heuristic: find, for every stock length still in
// the rack, the combination of remaining parts that fills it best; take the one
// with the lowest price per millimetre of parts cut; cut as many identical
// bars that way as the quantities allow; repeat.
func (s *barSolver) patterns() ([]barUse, []int) {
	left := s.remaining()
	avail := s.available()
	var uses []barUse
	for {
		bestStock, bestFill := -1, 0
		var bestCounts []int
		for si := range s.job.Stock {
			if avail[si] == 0 || s.cap[si] <= 0 {
				continue
			}
			counts, fill := fillBar(s.cap[si], s.weight, left)
			if fill == 0 {
				continue
			}
			if bestStock < 0 || s.cheaperPerMM(si, fill, bestStock, bestFill) {
				bestStock, bestFill, bestCounts = si, fill, counts
			}
		}
		if bestStock < 0 {
			return uses, left
		}
		repeat := MaxQty * 10
		var pieces []int
		for pi, c := range bestCounts {
			if c == 0 {
				continue
			}
			repeat = min(repeat, left[pi]/c)
			for range c {
				pieces = append(pieces, pi)
			}
		}
		if avail[bestStock] > 0 {
			repeat = min(repeat, avail[bestStock])
		}
		for range repeat {
			uses = append(uses, barUse{stock: bestStock, pieces: pieces})
		}
		for pi, c := range bestCounts {
			left[pi] -= c * repeat
		}
		if avail[bestStock] > 0 {
			avail[bestStock] -= repeat
		}
	}
}

// cheaperPerMM reports whether stock a filled to fa is a better buy than stock
// b filled to fb: lower price per millimetre of parts, then less left over.
func (s *barSolver) cheaperPerMM(a, fa, b, fb int) bool {
	ca, cb := int64(s.job.Stock[a].Cost), int64(s.job.Stock[b].Cost)
	lhs, rhs := ca*int64(fb), cb*int64(fa)
	if lhs != rhs {
		return lhs < rhs
	}
	return s.cap[a]-fa < s.cap[b]-fb
}

// fillBar solves the bounded subset-sum: the multiset of parts, at most
// left[i] of part i, whose weights add up closest to capacity without going
// over. Quantities are split into powers of two so the table stays small.
func fillBar(capacity int, weight, left []int) ([]int, int) {
	type unit struct{ part, n, w int }
	var units []unit
	order := make([]int, len(weight))
	for i := range order {
		order[i] = i
	}
	// Longest parts first, so that among equally good fills the one that
	// uses up the awkward long parts wins.
	sort.SliceStable(order, func(a, b int) bool { return weight[order[a]] > weight[order[b]] })
	for _, i := range order {
		c := min(left[i], capacity/weight[i])
		for k := 1; c > 0; k *= 2 {
			take := min(k, c)
			units = append(units, unit{i, take, take * weight[i]})
			c -= take
		}
	}
	// from[x] is the first unit that made total x reachable, or -1. Because
	// totals are scanned downwards, the unit that reached x−w was earlier
	// still, so following from[] never uses a unit twice.
	from := make([]int32, capacity+1)
	for i := range from {
		from[i] = -1
	}
	reach := make([]bool, capacity+1)
	reach[0] = true
	top := 0
	for ui, u := range units {
		for x := min(capacity, top+u.w); x >= u.w; x-- {
			if !reach[x] && reach[x-u.w] {
				reach[x] = true
				from[x] = int32(ui)
				top = max(top, x)
			}
		}
		if top == capacity {
			break
		}
	}
	counts := make([]int, len(weight))
	for x := top; x > 0; {
		u := units[from[x]]
		counts[u.part] += u.n
		x -= u.w
	}
	return counts, top
}

// decreasing is first fit (or best fit) decreasing: longest piece first, into
// the first (or tightest) open bar it fits, else into a new bar of the stock
// with the lowest price per millimetre. Afterwards every bar is swapped down to
// the cheapest stock still in the rack that holds what was put on it.
func (s *barSolver) decreasing(bestFit bool) ([]barUse, []int) {
	left := s.remaining()
	avail := s.available()
	var order []int
	for pi, p := range s.job.Parts {
		for range p.Qty {
			order = append(order, pi)
		}
	}
	sort.SliceStable(order, func(a, b int) bool { return s.weight[order[a]] > s.weight[order[b]] })

	var uses []barUse
	var room []int
	for _, pi := range order {
		w := s.weight[pi]
		at := -1
		for b := range uses {
			if room[b] < w {
				continue
			}
			if !bestFit {
				at = b
				break
			}
			if at < 0 || room[b] < room[at] {
				at = b
			}
		}
		if at < 0 {
			si := -1
			for k := range s.job.Stock {
				if avail[k] == 0 || s.cap[k] < w {
					continue
				}
				if si < 0 || s.cheaperPerMM(k, s.cap[k], si, s.cap[si]) {
					si = k
				}
			}
			if si < 0 {
				continue // stays in left
			}
			if avail[si] > 0 {
				avail[si]--
			}
			uses = append(uses, barUse{stock: si})
			room = append(room, s.cap[si])
			at = len(uses) - 1
		}
		uses[at].pieces = append(uses[at].pieces, pi)
		room[at] -= w
		left[pi]--
	}

	// Swap each bar down to the cheapest stock that still holds it.
	for b := range uses {
		used := s.cap[uses[b].stock] - room[b]
		cur := uses[b].stock
		for k := range s.job.Stock {
			if k == cur || avail[k] == 0 || s.cap[k] < used {
				continue
			}
			if s.job.Stock[k].Cost < s.job.Stock[cur].Cost ||
				(s.job.Stock[k].Cost == s.job.Stock[cur].Cost && s.cap[k] < s.cap[cur]) {
				cur = k
			}
		}
		if cur != uses[b].stock {
			if avail[uses[b].stock] >= 0 {
				avail[uses[b].stock]++
			}
			if avail[cur] > 0 {
				avail[cur]--
			}
			uses[b].stock = cur
		}
	}
	return uses, left
}

// plan turns a working solution into the report: patterns grouped, losses
// measured, the price split over the parts.
func (s *barSolver) plan(method string, uses []barUse, left []int) (BarPlan, error) {
	set := s.job.Settings
	plan := BarPlan{Method: method, Patterns: []BarPattern{}, PartCosts: []PartCost{}, Stock: []StockUse{}, Unplaced: []Unplaced{}}

	// Group identical bars.
	type group struct {
		use   barUse
		count int
	}
	index := map[string]int{}
	var groups []group
	for _, u := range uses {
		pieces := append([]int(nil), u.pieces...)
		sort.Slice(pieces, func(a, b int) bool {
			la, lb := s.job.Parts[pieces[a]].Length, s.job.Parts[pieces[b]].Length
			if la != lb {
				return la > lb
			}
			return pieces[a] < pieces[b]
		})
		key := fmt.Sprint(u.stock, pieces)
		if gi, ok := index[key]; ok {
			groups[gi].count++
			continue
		}
		index[key] = len(groups)
		groups = append(groups, group{barUse{u.stock, pieces}, 1})
	}

	partTotals := make([]Money, len(s.job.Parts))
	placed := make([]int, len(s.job.Parts))
	stockUsed := make([]int, len(s.job.Stock))
	sum := &plan.Summary
	for _, g := range groups {
		st := s.job.Stock[g.use.stock]
		p := BarPattern{Stock: st.Name, StockLength: st.Length, Count: g.count, CostEach: st.Cost, Trim: set.Trim, Cuts: []Cut{}}
		at := set.Trim
		for _, pi := range g.use.pieces {
			part := s.job.Parts[pi]
			p.Cuts = append(p.Cuts, Cut{Part: part.Name, Length: part.Length, Offset: at})
			at += part.Length + set.Kerf
			p.PartsLength += part.Length
		}
		n := len(g.use.pieces)
		usable := st.Length - set.Trim
		rest := usable - p.PartsLength - (n-1)*set.Kerf
		switch {
		case rest <= 0: // pieces fill the bar exactly
			p.KerfLoss = (n - 1) * set.Kerf
		case rest <= set.Kerf: // the last cut turns what is left to swarf
			p.KerfLoss = (n-1)*set.Kerf + rest
		default:
			p.KerfLoss = n * set.Kerf
			p.Offcut = rest - set.Kerf
		}
		if set.MinRemnant > 0 && p.Offcut >= set.MinRemnant {
			p.Remnant = true
			p.RemnantCredit = MulDiv(st.Cost, int64(p.Offcut), int64(st.Length))
		}
		p.YieldBP = basisPoints(int64(p.PartsLength), int64(st.Length))

		// The bar's price, less the remnant going back on the rack, is shared
		// over its pieces by length: scrap and kerf are paid for by the parts
		// that caused them.
		weights := make([]int64, n)
		for k, pi := range g.use.pieces {
			weights[k] = int64(s.job.Parts[pi].Length)
		}
		shares, err := Allocate(st.Cost-p.RemnantCredit, weights)
		if err != nil {
			return BarPlan{}, err
		}
		for k, pi := range g.use.pieces {
			partTotals[pi] += shares[k] * Money(g.count)
			placed[pi] += g.count
		}

		c := int64(g.count)
		sum.Bars += g.count
		sum.Pieces += n * g.count
		sum.StockLength += int64(st.Length) * c
		sum.PartsLength += int64(p.PartsLength) * c
		sum.TrimLoss += int64(set.Trim) * c
		sum.KerfLoss += int64(p.KerfLoss) * c
		if p.Remnant {
			sum.RemnantLength += int64(p.Offcut) * c
		} else {
			sum.ScrapLength += int64(p.Offcut) * c
		}
		sum.GrossCost += st.Cost * Money(g.count)
		sum.RemnantCredit += p.RemnantCredit * Money(g.count)
		stockUsed[g.use.stock] += g.count
		plan.Patterns = append(plan.Patterns, p)
	}
	sum.NetCost = sum.GrossCost - sum.RemnantCredit
	sum.YieldBP = basisPoints(sum.PartsLength, sum.StockLength)
	sum.WasteBP = basisPoints(sum.TrimLoss+sum.KerfLoss+sum.ScrapLength, sum.StockLength)

	// Most-used pattern first: it is the one the operator sets the stop for.
	sort.SliceStable(plan.Patterns, func(a, b int) bool { return plan.Patterns[a].Count > plan.Patterns[b].Count })

	if len(s.job.Stock) == 1 && s.cap[0] > 0 {
		var need int64
		for pi, p := range s.job.Parts {
			need += int64(s.weight[pi]) * int64(p.Qty-left[pi])
		}
		sum.LowerBoundBars = int((need + int64(s.cap[0]) - 1) / int64(s.cap[0]))
	}

	for pi, p := range s.job.Parts {
		if placed[pi] > 0 {
			plan.PartCosts = append(plan.PartCosts, PartCost{
				Part: p.Name, Placed: placed[pi], Total: partTotals[pi],
				Each: MulDiv(partTotals[pi], 1, int64(placed[pi])),
			})
		}
		if left[pi] > 0 {
			plan.Unplaced = append(plan.Unplaced, Unplaced{Part: p.Name, Qty: left[pi], Reason: s.whyNot(pi)})
		}
	}
	for si, st := range s.job.Stock {
		plan.Stock = append(plan.Stock, StockUse{Stock: st.Name, Used: stockUsed[si], Available: st.Qty})
	}
	return plan, nil
}

func (s *barSolver) whyNot(pi int) string {
	fits := false
	for si := range s.job.Stock {
		if s.cap[si] >= s.weight[pi] {
			fits = true
		}
	}
	if !fits {
		longest := 0
		for _, st := range s.job.Stock {
			longest = max(longest, st.Length-s.job.Settings.Trim)
		}
		if len(s.job.Stock) == 0 {
			return "no bar stock is listed"
		}
		return fmt.Sprintf("longer than the longest usable bar (%d mm after end trim)", longest)
	}
	return "the rack runs out of bars long enough for it"
}

// Describe is a one-line summary of the plan for logs and the command line.
func (p BarPlan) Describe() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%d bars, yield %s, net material %s", p.Summary.Bars, PercentBP(p.Summary.YieldBP), p.Summary.NetCost)
	if n := unplacedQty(p.Unplaced); n > 0 {
		fmt.Fprintf(&b, ", %d pieces not placed", n)
	}
	return b.String()
}

// PercentBP formats basis points as a percentage with two decimals.
func PercentBP(bp int) string {
	return fmt.Sprintf("%d.%02d%%", bp/100, bp%100)
}
