package nest

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// The day's parts usually arrive as a spreadsheet: a column of names, a column
// of sizes, a column of quantities. These read that, and write the plan back
// out as a cut list the saw or the cutter operator can work down.

// readRows reads every record with the file line it started on, so a warning
// names the line the owner sees in their editor even when blank lines were
// skipped.
func readRows(r io.Reader) ([][]string, []int, error) {
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = -1
	cr.TrimLeadingSpace = true
	var rows [][]string
	var lines []int
	for {
		row, err := cr.Read()
		if err == io.EOF {
			return rows, lines, nil
		}
		if err != nil {
			return nil, nil, fmt.Errorf("could not read the CSV: %w", err)
		}
		line, _ := cr.FieldPos(0)
		rows = append(rows, row)
		lines = append(lines, line)
	}
}

// headerRow reports whether a row is a header: its second cell is not a
// number.
func headerRow(row []string) bool {
	if len(row) < 2 {
		return false
	}
	_, err := strconv.Atoi(strings.TrimSpace(row[1]))
	return err != nil
}

func atoi(line int, what, raw string) (int, error) {
	v, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return 0, fmt.Errorf("line %d: %s %q is not a whole number of mm", line, what, raw)
	}
	return v, nil
}

// ReadBarPartsCSV reads name,length[,qty] rows. A missing quantity is one.
// Rows with the same name are added together. A bad row is skipped with a
// warning naming its line, so one typo does not refuse the whole list.
func ReadBarPartsCSV(r io.Reader) ([]Piece, []string, error) {
	rows, lines, err := readRows(r)
	if err != nil {
		return nil, nil, err
	}
	var out []Piece
	var warnings []string
	at := map[string]int{}
	for i, row := range rows {
		line := lines[i]
		if i == 0 && headerRow(row) {
			continue
		}
		if blank(row) {
			continue
		}
		if len(row) < 2 {
			warnings = append(warnings, fmt.Sprintf("line %d: needs at least a name and a length", line))
			continue
		}
		name := strings.TrimSpace(row[0])
		length, err := atoi(line, "length", row[1])
		if err != nil {
			warnings = append(warnings, err.Error())
			continue
		}
		qty := 1
		if len(row) > 2 && strings.TrimSpace(row[2]) != "" {
			if qty, err = atoi(line, "quantity", row[2]); err != nil {
				warnings = append(warnings, err.Error())
				continue
			}
		}
		p := Piece{Name: name, Length: length, Qty: qty}
		if err := (BarJob{Parts: []Piece{p}}).Validate(); err != nil {
			warnings = append(warnings, fmt.Sprintf("line %d: %v", line, err))
			continue
		}
		if k, ok := at[name]; ok {
			if out[k].Length != length {
				warnings = append(warnings, fmt.Sprintf("line %d: %q appears again with a different length; give it a different name", line, name))
				continue
			}
			out[k].Qty += qty
			continue
		}
		at[name] = len(out)
		out = append(out, p)
	}
	if len(out) == 0 {
		return nil, warnings, errors.New("no usable rows: expected name,length,qty")
	}
	return out, warnings, nil
}

// ReadSheetPartsCSV reads name,width,height[,qty[,rotate]] rows. Rotate is
// "yes" or "no"; left blank, rotation is allowed.
func ReadSheetPartsCSV(r io.Reader) ([]Rect, []string, error) {
	rows, lines, err := readRows(r)
	if err != nil {
		return nil, nil, err
	}
	var out []Rect
	var warnings []string
	at := map[string]int{}
	for i, row := range rows {
		line := lines[i]
		if i == 0 && headerRow(row) {
			continue
		}
		if blank(row) {
			continue
		}
		if len(row) < 3 {
			warnings = append(warnings, fmt.Sprintf("line %d: needs at least a name, a width and a height", line))
			continue
		}
		name := strings.TrimSpace(row[0])
		w, err := atoi(line, "width", row[1])
		if err != nil {
			warnings = append(warnings, err.Error())
			continue
		}
		h, err := atoi(line, "height", row[2])
		if err != nil {
			warnings = append(warnings, err.Error())
			continue
		}
		qty := 1
		if len(row) > 3 && strings.TrimSpace(row[3]) != "" {
			if qty, err = atoi(line, "quantity", row[3]); err != nil {
				warnings = append(warnings, err.Error())
				continue
			}
		}
		rotate := true
		if len(row) > 4 {
			switch strings.ToLower(strings.TrimSpace(row[4])) {
			case "", "yes", "y", "true", "1":
			case "no", "n", "false", "0":
				rotate = false
			default:
				warnings = append(warnings, fmt.Sprintf("line %d: rotate %q is not yes or no", line, row[4]))
				continue
			}
		}
		p := Rect{Name: name, Width: w, Height: h, Qty: qty, Rotate: rotate}
		if err := (SheetJob{Parts: []Rect{p}}).Validate(); err != nil {
			warnings = append(warnings, fmt.Sprintf("line %d: %v", line, err))
			continue
		}
		if k, ok := at[name]; ok {
			if out[k].Width != w || out[k].Height != h {
				warnings = append(warnings, fmt.Sprintf("line %d: %q appears again with a different size; give it a different name", line, name))
				continue
			}
			out[k].Qty += qty
			continue
		}
		at[name] = len(out)
		out = append(out, p)
	}
	if len(out) == 0 {
		return nil, warnings, errors.New("no usable rows: expected name,width,height,qty,rotate")
	}
	return out, warnings, nil
}

func blank(row []string) bool {
	for _, c := range row {
		if strings.TrimSpace(c) != "" {
			return false
		}
	}
	return true
}

// cell stops a name typed as "=SUM(...)" from becoming a live formula when the
// cut list is opened in a spreadsheet.
func cell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// WriteBarCutList writes one row per piece position in each pattern, followed
// by the cost per part.
func WriteBarCutList(w io.Writer, p BarPlan) error {
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"pattern", "stock", "stock_length_mm", "bars", "position", "part", "length_mm", "start_mm", "offcut_mm", "offcut_kept"})
	for i, pat := range p.Patterns {
		for k, c := range pat.Cuts {
			kept := "no"
			if pat.Remnant {
				kept = "yes"
			}
			_ = cw.Write([]string{strconv.Itoa(i + 1), cell(pat.Stock), strconv.Itoa(pat.StockLength), strconv.Itoa(pat.Count),
				strconv.Itoa(k + 1), cell(c.Part), strconv.Itoa(c.Length), strconv.Itoa(c.Offset), strconv.Itoa(pat.Offcut), kept})
		}
	}
	writePartCosts(cw, p.PartCosts, p.Unplaced)
	cw.Flush()
	return cw.Error()
}

// WriteSheetCutList writes one row per placed part on each layout, followed by
// the cost per part.
func WriteSheetCutList(w io.Writer, p SheetPlan) error {
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"layout", "stock", "sheet_mm", "sheets", "part", "x_mm", "y_mm", "width_mm", "height_mm", "rotated"})
	for i, lay := range p.Layouts {
		for _, pl := range lay.Placements {
			rot := "no"
			if pl.Rotated {
				rot = "yes"
			}
			_ = cw.Write([]string{strconv.Itoa(i + 1), cell(lay.Stock), fmt.Sprintf("%dx%d", lay.Width, lay.Height), strconv.Itoa(lay.Count),
				cell(pl.Part), strconv.Itoa(pl.X), strconv.Itoa(pl.Y), strconv.Itoa(pl.W), strconv.Itoa(pl.H), rot})
		}
	}
	writePartCosts(cw, p.PartCosts, p.Unplaced)
	cw.Flush()
	return cw.Error()
}

func writePartCosts(cw *csv.Writer, costs []PartCost, unplaced []Unplaced) {
	_ = cw.Write(nil)
	_ = cw.Write([]string{"part", "placed", "material_total", "material_each"})
	for _, c := range costs {
		_ = cw.Write([]string{cell(c.Part), strconv.Itoa(c.Placed), c.Total.String(), c.Each.String()})
	}
	if len(unplaced) > 0 {
		_ = cw.Write(nil)
		_ = cw.Write([]string{"not placed", "qty", "reason"})
		for _, u := range unplaced {
			_ = cw.Write([]string{cell(u.Part), strconv.Itoa(u.Qty), u.Reason})
		}
	}
}
