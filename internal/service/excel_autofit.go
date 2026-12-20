package service

import (
	"math"
	"sort"
	"strings"
	"unicode"

	"github.com/xuri/excelize/v2"
)

type excelMergeRect struct {
	startCol int
	startRow int
	endCol   int
	endRow   int
	val      string
}

type excelCellCoord struct {
	col int
	row int
}

// autoFitWorkbook calculates and applies content-based column widths for every sheet in f.
func autoFitWorkbook(f *excelize.File) {
	for _, sheet := range f.GetSheetList() {
		autoFitSheetColumns(f, sheet)
	}
}

func autoFitSheetColumns(f *excelize.File, sheet string) {
	rows, err := f.GetRows(sheet)
	if err != nil {
		return
	}
	merges, _ := f.GetMergeCells(sheet)

	var mergeRects []excelMergeRect
	inMultiColMerge := make(map[excelCellCoord]bool)
	for _, m := range merges {
		sc, sr, err1 := excelize.CellNameToCoordinates(m.GetStartAxis())
		ec, er, err2 := excelize.CellNameToCoordinates(m.GetEndAxis())
		if err1 != nil || err2 != nil {
			continue
		}
		if sc > ec {
			sc, ec = ec, sc
		}
		if sr > er {
			sr, er = er, sr
		}
		mergeRects = append(mergeRects, excelMergeRect{
			startCol: sc,
			startRow: sr,
			endCol:   ec,
			endRow:   er,
			val:      m.GetCellValue(),
		})
		if ec > sc {
			for r := sr; r <= er; r++ {
				for c := sc; c <= ec; c++ {
					inMultiColMerge[excelCellCoord{col: c, row: r}] = true
				}
			}
		}
	}

	colWidth := make(map[int]float64)

	// Pass 1: measure single-column cells (including vertical-only merges).
	for rIdx, row := range rows {
		rowNo := rIdx + 1
		for cIdx, val := range row {
			colNo := cIdx + 1
			if inMultiColMerge[excelCellCoord{col: colNo, row: rowNo}] {
				continue
			}
			if strings.TrimSpace(val) == "" {
				continue
			}
			w := calcExcelCellWidth(val)
			if w > colWidth[colNo] {
				colWidth[colNo] = w
			}
		}
	}

	// Pass 2: measure 2-column merges and distribute any deficit equally.
	var wideMerges []excelMergeRect
	for _, mr := range mergeRects {
		span := mr.endCol - mr.startCol
		if span == 1 {
			if strings.TrimSpace(mr.val) == "" {
				continue
			}
			need := calcExcelCellWidth(mr.val)
			curSum := colWidth[mr.startCol] + colWidth[mr.endCol]
			if need > curSum {
				add := (need - curSum) / 2.0
				colWidth[mr.startCol] += add
				colWidth[mr.endCol] += add
			}
		} else if span >= 2 {
			wideMerges = append(wideMerges, mr)
		}
	}

	// Pass 3: measure 3+-column merges from narrowest to widest without bloating
	// leading index/ruler columns or empty spacer columns.
	sort.SliceStable(wideMerges, func(i, j int) bool {
		return (wideMerges[i].endCol - wideMerges[i].startCol) < (wideMerges[j].endCol - wideMerges[j].startCol)
	})
	for _, mr := range wideMerges {
		if strings.TrimSpace(mr.val) == "" {
			continue
		}
		need := calcExcelCellWidth(mr.val)
		curSum := 0.0
		for c := mr.startCol; c <= mr.endCol; c++ {
			curSum += colWidth[c]
		}
		if need <= curSum {
			continue
		}

		var targets []int
		for c := mr.startCol + 1; c <= mr.endCol; c++ {
			if colWidth[c] > 0 {
				targets = append(targets, c)
			}
		}
		if len(targets) == 0 {
			if colWidth[mr.startCol] == 0 {
				for c := mr.startCol; c <= mr.endCol; c++ {
					targets = append(targets, c)
				}
			} else {
				for c := mr.startCol + 1; c <= mr.endCol; c++ {
					targets = append(targets, c)
				}
			}
		}
		if len(targets) == 0 {
			continue
		}
		add := (need - curSum) / float64(len(targets))
		for _, c := range targets {
			colWidth[c] += add
		}
	}

	for colNo, w := range colWidth {
		if w <= 0 {
			continue
		}
		if w < 6.5 {
			w = 6.5
		} else if w > 120.0 {
			w = 120.0
		}
		w = math.Round(w*100) / 100
		if colName, err := excelize.ColumnNumberToName(colNo); err == nil {
			_ = f.SetColWidth(sheet, colName, colName, w)
		}
	}
}

func calcExcelCellWidth(s string) float64 {
	maxLine := 0.0
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimRight(line, "\r")
		w := 0.0
		for _, r := range line {
			switch {
			case unicode.Is(unicode.Han, r) || isEastAsianWide(r):
				w += 2.2
			case (r >= 'A' && r <= 'Z') || r == 'W' || r == 'M' || r == '%' || r == '@':
				w += 1.15
			default:
				w += 1.0
			}
		}
		if w > maxLine {
			maxLine = w
		}
	}
	return maxLine + 3.5
}

func isEastAsianWide(r rune) bool {
	return (r >= 0x1100 && r <= 0x115F) ||
		(r >= 0x2000 && r <= 0x206F && (r == '—' || r == '–' || r == '…')) ||
		(r >= 0x2E80 && r <= 0xA4CF) ||
		(r >= 0xAC00 && r <= 0xD7A3) ||
		(r >= 0xF900 && r <= 0xFAFF) ||
		(r >= 0xFE10 && r <= 0xFE19) ||
		(r >= 0xFE30 && r <= 0xFE6F) ||
		(r >= 0xFF00 && r <= 0xFF60) ||
		(r >= 0xFFE0 && r <= 0xFFE6)
}
