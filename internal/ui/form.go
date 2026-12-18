package ui

type formRow struct {
	table              []totalLine
	submit             func()
	tiles              []benchTile
	label, value, kind string
	fraction           float64
	buttons            []formButton
	edit               func(string)
	hint               string
}
type formButton struct {
	label  string
	action func()
	active bool
}

func heading(text string) formRow      { return formRow{kind: "title", label: text} }
func hint(text string) formRow         { return formRow{kind: "note", label: text} }
func warning(text string) formRow      { return formRow{kind: "warning", label: text} }
func fact(label, value string) formRow { return formRow{label: label, value: value} }
func field(label string, value *string, placeholder string) formRow {
	return formRow{label: label, value: *value, hint: placeholder, edit: func(s string) { *value = s }}
}
func buttons(b ...formButton) formRow               { return formRow{buttons: b} }
func button(label string, action func()) formButton { return formButton{label: label, action: action} }

func callout(text string) formRow { return formRow{kind: "callout", label: text} }

func primary(label string, action func()) formRow {
	return formRow{kind: "primary", buttons: []formButton{button(label, action)}}
}
