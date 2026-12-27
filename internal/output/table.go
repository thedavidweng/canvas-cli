package output

import (
	"io"
	"os"
	"unicode/utf8"
)

const (
	spacePadding = "                                "
	dashPadding  = "--------------------------------"
)

// Table holds column headers and row data for human-readable output.
type Table struct {
	Headers []string
	Rows    [][]string
}

// Render writes a formatted ASCII table to w. Headers are bold when the output
// is a terminal and noColor is false; otherwise no ANSI escape codes are emitted.
func (t Table) Render(w io.Writer, noColor bool) error {
	if len(t.Headers) == 0 {
		return nil
	}

	color := !noColor && isTerminalWriter(w)
	_, err := w.Write(t.render(color))
	return err
}

func (t Table) render(color bool) []byte {
	numCols := len(t.Headers)
	colWidths := make([]int, numCols)

	for i, h := range t.Headers {
		colWidths[i] = len(h)
	}

	for _, row := range t.Rows {
		for i, cell := range row {
			if i < numCols && len(cell) > colWidths[i] {
				colWidths[i] = len(cell)
			}
		}
	}

	buf := make([]byte, 0, t.renderSize(colWidths, color))
	for i, h := range t.Headers {
		if i > 0 {
			buf = append(buf, ' ', ' ')
		}
		if color {
			buf = append(buf, "\x1b[1m"...)
		}
		buf = appendPadded(buf, h, colWidths[i])
		if color {
			buf = append(buf, "\x1b[0m"...)
		}
	}
	buf = append(buf, '\n')

	for i := range t.Headers {
		if i > 0 {
			buf = append(buf, ' ', ' ')
		}
		buf = appendRepeated(buf, dashPadding, colWidths[i])
	}
	buf = append(buf, '\n')

	for _, row := range t.Rows {
		for i := range numCols {
			if i > 0 {
				buf = append(buf, ' ', ' ')
			}
			cell := ""
			if i < len(row) {
				cell = row[i]
			}
			buf = appendPadded(buf, cell, colWidths[i])
		}
		buf = append(buf, '\n')
	}
	return buf
}

func (t Table) renderSize(colWidths []int, color bool) int {
	numCols := len(colWidths)
	separatorSize := 2*(numCols-1) + 1
	for _, width := range colWidths {
		separatorSize += width
	}

	size := separatorSize
	size += t.lineSize(t.Headers, colWidths)
	if color {
		size += 8 * numCols
	}
	for _, row := range t.Rows {
		size += t.lineSize(row, colWidths)
	}
	return size
}

func (t Table) lineSize(cells []string, colWidths []int) int {
	size := 2*(len(colWidths)-1) + 1
	for i, width := range colWidths {
		cell := ""
		if i < len(cells) {
			cell = cells[i]
		}
		size += len(cell) + paddingLen(cell, width)
	}
	return size
}

func paddingLen(s string, width int) int {
	if n := width - utf8.RuneCountInString(s); n > 0 {
		return n
	}
	return 0
}

func appendPadded(buf []byte, s string, width int) []byte {
	buf = append(buf, s...)
	return appendRepeated(buf, spacePadding, paddingLen(s, width))
}

func appendRepeated(buf []byte, padding string, count int) []byte {
	for count >= len(padding) {
		buf = append(buf, padding...)
		count -= len(padding)
	}
	return append(buf, padding[:count]...)
}

func isTerminalWriter(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeCharDevice != 0
}
