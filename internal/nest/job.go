package nest

import (
	"errors"
	"fmt"
	"strings"
)

// Limits keep one solve to a size that finishes in well under a second on an
// ordinary laptop. They are far above a day's work in a small shop.
const (
	MaxLength      = 100_000 // mm; a 100 m coil is the longest thing anyone saws to length
	MaxKerf        = 50      // mm
	MaxQty         = 10_000  // pieces of one part, or stock items of one kind
	MaxBarPieces   = 20_000  // pieces in one bar job
	MaxSheetPieces = 3_000   // pieces in one sheet job
	MaxRows        = 500     // stock or part rows
	MaxNameLen     = 80
)

// Bar is a kind of bar, tube, angle or extrusion in the rack.
type Bar struct {
	Name   string `json:"name"`
	Length int    `json:"length"` // mm, as bought
	Qty    int    `json:"qty"`    // how many are in the rack; 0 means as many as needed
	Cost   Money  `json:"cost"`   // per bar, minor units
}

// Piece is a part to be cut from bar stock.
type Piece struct {
	Name   string `json:"name"`
	Length int    `json:"length"` // mm, finished length
	Qty    int    `json:"qty"`
}

// BarSettings are the shop's own numbers for the saw.
type BarSettings struct {
	Kerf int `json:"kerf"` // mm lost to each cut
	Trim int `json:"trim"` // mm squared off the start of every bar before the first part
	// MinRemnant is the shortest offcut worth putting back in the rack. An
	// offcut at least this long is a remnant: it is not scrap, and its share of
	// the bar's price is credited back rather than charged to the job. Zero
	// treats every offcut as scrap.
	MinRemnant int `json:"minRemnant"`
}

// BarJob is everything the bar solver needs.
type BarJob struct {
	Stock    []Bar       `json:"stock"`
	Parts    []Piece     `json:"parts"`
	Settings BarSettings `json:"settings"`
}

// Sheet is a kind of plate or sheet in stock.
type Sheet struct {
	Name   string `json:"name"`
	Width  int    `json:"width"`  // mm
	Height int    `json:"height"` // mm
	Qty    int    `json:"qty"`    // 0 means as many as needed
	Cost   Money  `json:"cost"`   // per sheet, minor units
}

// Rect is a rectangular part to be nested on sheets.
type Rect struct {
	Name   string `json:"name"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Qty    int    `json:"qty"`
	// Rotate allows the part to be turned 90 degrees. Leave it off when the
	// part must follow the grain, the brushing direction or the rolling
	// direction of the sheet.
	Rotate bool `json:"rotate"`
}

// SheetSettings are the shop's own numbers for the cutter.
type SheetSettings struct {
	Gap    int `json:"gap"`    // mm between neighbouring parts: kerf plus any bridge
	Margin int `json:"margin"` // mm left clear round the sheet edge for clamps and the rough edge
	// MinRemnant is the shortest side, in mm, of an uncut rectangle worth
	// keeping. The largest such rectangle on each sheet is reported as a
	// remnant and its share of the sheet's price credited back. Zero treats
	// everything uncut as scrap.
	MinRemnant int `json:"minRemnant"`
}

// SheetJob is everything the sheet solver needs.
type SheetJob struct {
	Stock    []Sheet       `json:"stock"`
	Parts    []Rect        `json:"parts"`
	Settings SheetSettings `json:"settings"`
}

// Job is the whole saved working state: the currency the prices are in, the
// bar job and the sheet job.
type Job struct {
	Currency string   `json:"currency"` // "INR" or "PHP"; only changes the symbol shown
	Bars     BarJob   `json:"bars"`
	Sheets   SheetJob `json:"sheets"`
}

// Normalise trims names and fills in defaults so a hand-edited file behaves.
func (j *Job) Normalise() {
	if j.Currency != "PHP" {
		j.Currency = "INR"
	}
	for i := range j.Bars.Stock {
		j.Bars.Stock[i].Name = strings.TrimSpace(j.Bars.Stock[i].Name)
	}
	for i := range j.Bars.Parts {
		j.Bars.Parts[i].Name = strings.TrimSpace(j.Bars.Parts[i].Name)
	}
	for i := range j.Sheets.Stock {
		j.Sheets.Stock[i].Name = strings.TrimSpace(j.Sheets.Stock[i].Name)
	}
	for i := range j.Sheets.Parts {
		j.Sheets.Parts[i].Name = strings.TrimSpace(j.Sheets.Parts[i].Name)
	}
	if j.Bars.Stock == nil {
		j.Bars.Stock = []Bar{}
	}
	if j.Bars.Parts == nil {
		j.Bars.Parts = []Piece{}
	}
	if j.Sheets.Stock == nil {
		j.Sheets.Stock = []Sheet{}
	}
	if j.Sheets.Parts == nil {
		j.Sheets.Parts = []Rect{}
	}
}

// Validate checks every row of both jobs. An empty job is valid: it is what a
// new data file holds.
func (j Job) Validate() error {
	if err := j.Bars.Validate(); err != nil {
		return fmt.Errorf("bar job: %w", err)
	}
	if err := j.Sheets.Validate(); err != nil {
		return fmt.Errorf("sheet job: %w", err)
	}
	return nil
}

func checkName(kind string, row int, name string) error {
	if name == "" {
		return fmt.Errorf("%s row %d needs a name", kind, row+1)
	}
	if len([]rune(name)) > MaxNameLen {
		return fmt.Errorf("%s row %d: name is longer than %d characters", kind, row+1, MaxNameLen)
	}
	return nil
}

func checkSize(what string, v int) error {
	if v <= 0 || v > MaxLength {
		return fmt.Errorf("%s must be between 1 and %d mm, not %d", what, MaxLength, v)
	}
	return nil
}

func checkMoney(what string, m Money) error {
	if m < 0 || m > maxMoney {
		return fmt.Errorf("%s must be between 0 and %s", what, maxMoney)
	}
	return nil
}

// Validate checks the bar job.
func (b BarJob) Validate() error {
	if len(b.Stock) > MaxRows || len(b.Parts) > MaxRows {
		return fmt.Errorf("at most %d stock rows and %d part rows", MaxRows, MaxRows)
	}
	s := b.Settings
	if s.Kerf < 0 || s.Kerf > MaxKerf {
		return fmt.Errorf("kerf must be between 0 and %d mm", MaxKerf)
	}
	if s.Trim < 0 || s.Trim > MaxLength {
		return errors.New("end trim cannot be negative")
	}
	if s.MinRemnant < 0 || s.MinRemnant > MaxLength {
		return errors.New("shortest remnant cannot be negative")
	}
	names := map[string]bool{}
	for i, st := range b.Stock {
		if err := checkName("stock", i, st.Name); err != nil {
			return err
		}
		if names[st.Name] {
			return fmt.Errorf("stock %q is listed twice", st.Name)
		}
		names[st.Name] = true
		if err := checkSize(fmt.Sprintf("stock %q length", st.Name), st.Length); err != nil {
			return err
		}
		if st.Qty < 0 || st.Qty > MaxQty {
			return fmt.Errorf("stock %q quantity must be between 0 (as many as needed) and %d", st.Name, MaxQty)
		}
		if err := checkMoney(fmt.Sprintf("stock %q price", st.Name), st.Cost); err != nil {
			return err
		}
	}
	total := 0
	names = map[string]bool{}
	for i, p := range b.Parts {
		if err := checkName("part", i, p.Name); err != nil {
			return err
		}
		if names[p.Name] {
			return fmt.Errorf("part %q is listed twice; add the quantities together", p.Name)
		}
		names[p.Name] = true
		if err := checkSize(fmt.Sprintf("part %q length", p.Name), p.Length); err != nil {
			return err
		}
		if p.Qty < 1 || p.Qty > MaxQty {
			return fmt.Errorf("part %q quantity must be between 1 and %d", p.Name, MaxQty)
		}
		total += p.Qty
	}
	if total > MaxBarPieces {
		return fmt.Errorf("%d pieces is more than one solve handles (%d); split the job", total, MaxBarPieces)
	}
	return nil
}

// Validate checks the sheet job.
func (sj SheetJob) Validate() error {
	if len(sj.Stock) > MaxRows || len(sj.Parts) > MaxRows {
		return fmt.Errorf("at most %d stock rows and %d part rows", MaxRows, MaxRows)
	}
	s := sj.Settings
	if s.Gap < 0 || s.Gap > MaxKerf {
		return fmt.Errorf("gap between parts must be between 0 and %d mm", MaxKerf)
	}
	if s.Margin < 0 || s.Margin > MaxLength {
		return errors.New("edge margin cannot be negative")
	}
	if s.MinRemnant < 0 || s.MinRemnant > MaxLength {
		return errors.New("shortest remnant side cannot be negative")
	}
	names := map[string]bool{}
	for i, st := range sj.Stock {
		if err := checkName("sheet", i, st.Name); err != nil {
			return err
		}
		if names[st.Name] {
			return fmt.Errorf("sheet %q is listed twice", st.Name)
		}
		names[st.Name] = true
		if err := checkSize(fmt.Sprintf("sheet %q width", st.Name), st.Width); err != nil {
			return err
		}
		if err := checkSize(fmt.Sprintf("sheet %q height", st.Name), st.Height); err != nil {
			return err
		}
		if st.Qty < 0 || st.Qty > MaxQty {
			return fmt.Errorf("sheet %q quantity must be between 0 (as many as needed) and %d", st.Name, MaxQty)
		}
		if err := checkMoney(fmt.Sprintf("sheet %q price", st.Name), st.Cost); err != nil {
			return err
		}
		if 2*s.Margin >= st.Width || 2*s.Margin >= st.Height {
			return fmt.Errorf("the edge margin leaves nothing usable on sheet %q", st.Name)
		}
	}
	total := 0
	names = map[string]bool{}
	for i, p := range sj.Parts {
		if err := checkName("part", i, p.Name); err != nil {
			return err
		}
		if names[p.Name] {
			return fmt.Errorf("part %q is listed twice; add the quantities together", p.Name)
		}
		names[p.Name] = true
		if err := checkSize(fmt.Sprintf("part %q width", p.Name), p.Width); err != nil {
			return err
		}
		if err := checkSize(fmt.Sprintf("part %q height", p.Name), p.Height); err != nil {
			return err
		}
		if p.Qty < 1 || p.Qty > MaxQty {
			return fmt.Errorf("part %q quantity must be between 1 and %d", p.Name, MaxQty)
		}
		total += p.Qty
	}
	if total > MaxSheetPieces {
		return fmt.Errorf("%d pieces is more than one solve handles (%d); split the job", total, MaxSheetPieces)
	}
	return nil
}

// Unplaced is a part, or some of its quantity, that the plan could not cut.
type Unplaced struct {
	Part   string `json:"part"`
	Qty    int    `json:"qty"`
	Reason string `json:"reason"`
}

// PartCost is what one part costs in material under the plan.
type PartCost struct {
	Part   string `json:"part"`
	Placed int    `json:"placed"`
	Total  Money  `json:"total"` // exact; the column adds up to the plan's net cost
	Each   Money  `json:"each"`  // Total ÷ Placed, rounded half up
}

// StockUse says how many of a stock item the plan draws from the rack.
type StockUse struct {
	Stock     string `json:"stock"`
	Used      int    `json:"used"`
	Available int    `json:"available"` // 0 means as many as needed
}

// basisPoints is part ÷ whole in hundredths of a per cent, rounded half up.
func basisPoints(part, whole int64) int {
	if whole <= 0 {
		return 0
	}
	return int((part*10000 + whole/2) / whole)
}
