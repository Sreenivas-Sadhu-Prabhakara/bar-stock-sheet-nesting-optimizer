package nest

import (
	"bytes"
	"strings"
	"testing"
)

func TestReadBarPartsCSV(t *testing.T) {
	in := "part,length_mm,qty\nLeg,725,8\nRail, 1180 ,4\n\nLeg,725,4\nBrace,abc,2\nStub,40\nLeg,700,1\n"
	parts, warnings, err := ReadBarPartsCSV(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if len(parts) != 3 || parts[0].Qty != 12 || parts[1].Length != 1180 || parts[2].Qty != 1 {
		t.Fatalf("parts %+v", parts)
	}
	if len(warnings) != 2 || !strings.Contains(warnings[0], "line 6") || !strings.Contains(warnings[1], "different length") {
		t.Fatalf("warnings %v", warnings)
	}
	if _, _, err := ReadBarPartsCSV(strings.NewReader("name,len\n")); err == nil {
		t.Error("an empty list was accepted")
	}
}

func TestReadSheetPartsCSV(t *testing.T) {
	in := "Gusset,150,150,20\nSide,800,400,2,no\nTop,600,300,1,maybe\nShort,10\n"
	parts, warnings, err := ReadSheetPartsCSV(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if len(parts) != 2 || !parts[0].Rotate || parts[1].Rotate || parts[0].Qty != 20 {
		t.Fatalf("parts %+v", parts)
	}
	if len(warnings) != 2 {
		t.Fatalf("warnings %v", warnings)
	}
}

func TestCutListsAreSpreadsheetSafe(t *testing.T) {
	plan := mustBars(t, BarJob{
		Stock: []Bar{{Name: "=HYPERLINK(1)", Length: 1000, Cost: 1000}},
		Parts: []Piece{{Name: "+A", Length: 400, Qty: 2}, {Name: "Long", Length: 2000, Qty: 1}},
	})
	var buf bytes.Buffer
	if err := WriteBarCutList(&buf, plan); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if strings.Contains(out, ",=HYPERLINK") || !strings.Contains(out, "'=HYPERLINK") || !strings.Contains(out, "'+A") {
		t.Fatalf("formula not neutralised:\n%s", out)
	}
	if !strings.Contains(out, "+A,2,10.00,5.00") || !strings.Contains(out, "not placed") {
		t.Fatalf("cut list:\n%s", out)
	}

	sp := mustSheets(t, SheetJob{
		Stock: []Sheet{{Name: "S", Width: 1000, Height: 1000, Cost: 500}},
		Parts: []Rect{{Name: "P", Width: 500, Height: 400, Qty: 2, Rotate: true}},
	})
	buf.Reset()
	if err := WriteSheetCutList(&buf, sp); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "1,S,1000x1000,1,P,") || !strings.Contains(buf.String(), "P,2,5.00,2.50") {
		t.Fatalf("sheet cut list:\n%s", buf.String())
	}
}

func TestJobNormaliseAndValidate(t *testing.T) {
	j := Job{Currency: "usd", Bars: BarJob{Parts: []Piece{{Name: "  A ", Length: 5, Qty: 1}}}}
	j.Normalise()
	if j.Currency != "INR" || j.Bars.Parts[0].Name != "A" || j.Sheets.Stock == nil {
		t.Fatalf("%+v", j)
	}
	if err := j.Validate(); err != nil {
		t.Fatal(err)
	}
	j.Sheets.Parts = []Rect{{Name: "x", Width: 1, Height: 1, Qty: 0}}
	if err := j.Validate(); err == nil || !strings.HasPrefix(err.Error(), "sheet job") {
		t.Fatalf("err %v", err)
	}
}
