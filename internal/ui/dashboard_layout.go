package ui

import (
	"fmt"

	"github.com/charmbracelet/bubbles/table"
	"github.com/charmbracelet/lipgloss"

	"watchtower/internal/models"
)

const (
	sidebarBreakpoint = 110
	sidebarWidthFull  = 35
	boxBorder         = 2 // left+right or top+bottom of a rounded border
	boxChrome         = 4 // rounded border + horizontal padding
	cellPad           = 2 // bubbles table Header/Cell Padding(0, 1)
	searchBoxRows     = 3
	tableBoxVChrome   = 2
	tableViewExtra    = 1 // bubbles table View is header + "\n" + viewport
)

// outerBox renders a bordered panel whose visible size is exactly outerW
// (and outerH when > 0). lipgloss Width/Height are pre-border, and MaxWidth
// applied on a bordered style clips the right/bottom edges — so we size to
// outer-2 and never MaxWidth the frame itself.
func outerBox(style lipgloss.Style, content string, outerW, outerH int) string {
	if outerW < 3 {
		outerW = 3
	}
	preW := outerW - boxBorder
	padX := style.GetHorizontalPadding()
	bodyW := preW - padX
	if bodyW < 1 {
		bodyW = 1
	}

	body := lipgloss.NewStyle().MaxWidth(bodyW).Render(content)
	if outerH <= 0 {
		return style.Width(preW).Render(body)
	}
	if outerH < 3 {
		outerH = 3
	}
	preH := outerH - boxBorder
	body = lipgloss.NewStyle().MaxWidth(bodyW).Height(preH).MaxHeight(preH).Render(content)
	return style.Width(preW).Height(preH).Render(body)
}

type dashLayout struct {
	width        int
	height       int
	contentWidth int
	showSidebar  bool
	sidebarWidth int
	tableWidth   int
	tableHeight  int
	columns      []table.Column
	compact      bool
}

func computeDashLayout(width, height int, socketsOff bool) dashLayout {
	if width < 1 {
		width = 80
	}
	if height < 1 {
		height = 24
	}

	// Boxes draw their own borders; layout widths are outer (visible) sizes.
	l := dashLayout{
		width:        width,
		height:       height,
		contentWidth: width,
		compact:      width < 120 || height < 28,
	}

	l.showSidebar = width >= sidebarBreakpoint
	if l.showSidebar {
		l.sidebarWidth = sidebarWidthFull
		l.tableWidth = width - l.sidebarWidth
		if l.tableWidth < 42 {
			l.showSidebar = false
			l.sidebarWidth = 0
			l.tableWidth = width
		}
	} else {
		l.tableWidth = width
	}

	inner := l.tableWidth - boxChrome
	if inner < 18 {
		inner = 18
	}
	l.columns = processTableColumns(inner, socketsOff)

	footerRows := 2
	if l.compact {
		footerRows = 3
	}
	chromeRows := searchBoxRows + tableBoxVChrome + footerRows + tableViewExtra
	l.tableHeight = height - chromeRows
	if l.tableHeight < 4 {
		l.tableHeight = 4
	}
	return l
}

func processTableColumns(inner int, socketsOff bool) []table.Column {
	if inner < 18 {
		inner = 18
	}

	type spec struct {
		title    string
		width    int
		optional bool
	}

	sockTitle := "SOCK"
	if socketsOff {
		sockTitle = "OFF"
	}

	cols := []spec{
		{title: "PID", width: 7},
		{title: "USER", width: 9, optional: true},
		{title: "NAME", width: 10},
		{title: "CPU%", width: 6},
		{title: "MEM%", width: 6, optional: true},
		{title: "MB", width: 6, optional: true},
		{title: sockTitle, width: 5, optional: true},
	}

	sum := func(cs []spec) int {
		n := 0
		for _, c := range cs {
			n += c.width + cellPad
		}
		return n
	}

	dropLastOptional := func(cs []spec) []spec {
		for i := len(cs) - 1; i >= 0; i-- {
			if cs[i].optional {
				return append(cs[:i], cs[i+1:]...)
			}
		}
		return cs
	}

	for sum(cols) > inner {
		next := dropLastOptional(cols)
		if len(next) == len(cols) {
			break
		}
		cols = next
	}

	for sum(cols) > inner {
		shrunk := false
		for i := range cols {
			minWidth := 3
			if cols[i].title == "NAME" {
				minWidth = 4
			}
			if cols[i].width > minWidth {
				cols[i].width--
				shrunk = true
				if sum(cols) <= inner {
					break
				}
			}
		}
		if !shrunk {
			break
		}
	}

	leftover := inner - sum(cols)
	if leftover > 0 {
		for i := range cols {
			if cols[i].title == "NAME" {
				cols[i].width += leftover
				break
			}
		}
	}

	out := make([]table.Column, len(cols))
	for i, c := range cols {
		out[i] = table.Column{Title: c.title, Width: c.width}
	}
	return out
}

func processRow(p *models.ProcessStats, name string, cols []table.Column) table.Row {
	sock := "-"
	if p.NumSockets != -1 {
		sock = fmt.Sprintf("%d", p.NumSockets)
	}
	values := map[string]string{
		"PID":  fmt.Sprintf("%d", p.PID),
		"USER": p.User,
		"NAME": name,
		"CPU%": fmt.Sprintf("%.1f", p.CPUPercentage),
		"MEM%": fmt.Sprintf("%.1f", p.MemPercentage),
		"MB":   fmt.Sprintf("%d", p.MemBytes/1024/1024),
		"SOCK": sock,
		"OFF":  sock,
	}
	row := make(table.Row, len(cols))
	for i, col := range cols {
		row[i] = values[col.Title]
	}
	return row
}

func columnWidthSum(cols []table.Column) int {
	n := 0
	for _, c := range cols {
		n += c.Width
	}
	return n
}
