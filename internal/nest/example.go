package nest

// ExampleJob is the worked example shown in the docs and loadable from the
// interface: a fabrication shop's day of gate frames from square tube and
// brackets from 2 mm mild steel sheet. The prices are made up for the example
// and are not market rates — type in what your supplier charges.
func ExampleJob() Job {
	return Job{
		Currency: "INR",
		Bars: BarJob{
			Stock: []Bar{
				{Name: "MS square tube 40x40x2, 6 m", Length: 6000, Qty: 0, Cost: 145000},
				{Name: "Same tube, 2.4 m remnant", Length: 2400, Qty: 2, Cost: 58000},
			},
			Parts: []Piece{
				{Name: "Gate stile", Length: 1800, Qty: 4},
				{Name: "Gate rail", Length: 1150, Qty: 6},
				{Name: "Picket", Length: 950, Qty: 12},
				{Name: "Diagonal brace", Length: 620, Qty: 4},
			},
			Settings: BarSettings{Kerf: 2, Trim: 5, MinRemnant: 600},
		},
		Sheets: SheetJob{
			Stock: []Sheet{
				{Name: "MS sheet 2 mm, 2500x1250", Width: 2500, Height: 1250, Qty: 0, Cost: 480000},
				{Name: "MS sheet 2 mm, 1250x1250", Width: 1250, Height: 1250, Qty: 2, Cost: 250000},
			},
			Parts: []Rect{
				{Name: "Base plate", Width: 300, Height: 200, Qty: 16, Rotate: true},
				{Name: "Gusset", Width: 150, Height: 150, Qty: 24, Rotate: true},
				{Name: "Side panel", Width: 900, Height: 450, Qty: 4, Rotate: false},
				{Name: "Cover", Width: 600, Height: 400, Qty: 3, Rotate: true},
			},
			Settings: SheetSettings{Gap: 3, Margin: 10, MinRemnant: 250},
		},
	}
}
