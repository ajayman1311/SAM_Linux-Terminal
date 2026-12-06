package shell

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

func RenderDBTable(filePath string) error {
	ext := strings.ToLower(filepath.Ext(filePath))
	var content string

	if ext == ".db" || ext == ".sqlite" || ext == ".sqlite3" {
		tablesOut, err := exec.Command("sqlite3", filePath, ".tables").Output()
		if err != nil {
			return fmt.Errorf("sqlite3 required for .db files: %w", err)
		}
		tables := strings.Fields(string(tablesOut))
		if len(tables) == 0 {
			fmt.Println("(No tables in SQLite DB)")
			return nil
		}
		csvOut, err := exec.Command("sqlite3", "-header", "-csv", filePath, "SELECT * FROM "+tables[0]+" LIMIT 200;").Output()
		if err != nil {
			return err
		}
		content = string(csvOut)
	} else {
		raw, err := os.ReadFile(filePath)
		if err != nil {
			return err
		}
		content = strings.TrimSpace(string(raw))
	}

	if content == "" {
		fmt.Println("(Empty dataset)")
		return nil
	}

	var headers []string
	var rows [][]string

	if strings.HasPrefix(content, "[") {
		var records []map[string]any
		if err := json.Unmarshal([]byte(content), &records); err != nil {
			return fmt.Errorf("invalid JSON DB format: %w", err)
		}
		if len(records) == 0 {
			fmt.Println("(0 rows)")
			return nil
		}
		for k := range records[0] {
			headers = append(headers, k)
		}
		sort.Strings(headers)
		for _, rec := range records {
			row := make([]string, len(headers))
			for i, h := range headers {
				if v, ok := rec[h]; ok && v != nil {
					row[i] = fmt.Sprintf("%v", v)
				} else {
					row[i] = "NULL"
				}
			}
			rows = append(rows, row)
		}
	} else {
		r := csv.NewReader(strings.NewReader(content))
		firstLine := strings.Split(content, "\n")[0]
		if strings.Contains(firstLine, "|") {
			r.Comma = '|'
		}
		all, err := r.ReadAll()
		if err != nil || len(all) == 0 {
			return fmt.Errorf("failed to parse tabular DB data: %w", err)
		}
		headers = all[0]
		rows = all[1:]
	}

	if len(rows) <= 18 {
		printFormattedGrid(headers, rows, 0, len(rows))
		return nil
	}

	return interactiveTableViewer(filePath, headers, rows)
}

func interactiveTableViewer(filePath string, headers []string, rows [][]string) error {
	fd := os.Stdin.Fd()
	orig, err := enableRawMode(fd)
	if err != nil {
		printFormattedGrid(headers, rows, 0, len(rows))
		return nil
	}
	defer restoreMode(fd, orig)

	offset := 0
	pageSize := 15
	b := make([]byte, 1)

	for {
		fmt.Print("\x1b[2J\x1b[H")
		end := offset + pageSize
		if end > len(rows) {
			end = len(rows)
		}
		printFormattedGrid(headers, rows, offset, end)
		fmt.Printf("\r\n\033[1;33m[Up/Down: Scroll | E: Export CSV | Q: Quit] Rows %d-%d of %d\033[0m\r\n", offset+1, end, len(rows))

		n, err := os.Stdin.Read(b)
		if err != nil || n == 0 {
			break
		}
		switch b[0] {
		case 'q', 'Q', 0x03, 0x1b:
			if b[0] == 0x1b {
				seq := make([]byte, 2)
				_, _ = os.Stdin.Read(seq)
				if seq[0] == '[' && seq[1] == 'A' {
					if offset > 0 {
						offset--
					}
					continue
				}
				if seq[0] == '[' && seq[1] == 'B' {
					if offset+pageSize < len(rows) {
						offset++
					}
					continue
				}
			}
			return nil
		case 'e', 'E':
			outName := filePath + "_export.csv"
			if f, err := os.Create(outName); err == nil {
				w := csv.NewWriter(f)
				_ = w.Write(headers)
				_ = w.WriteAll(rows)
				w.Flush()
				_ = f.Close()
				fmt.Printf("\r\n\033[1;32mExported to %s\033[0m\r\n", outName)
			}
		}
	}
	return nil
}

func printFormattedGrid(headers []string, rows [][]string, start, end int) {
	colCount := len(headers)
	widths := make([]int, colCount)

	for i, h := range headers {
		headers[i] = strings.TrimSpace(h)
		widths[i] = len(headers[i])
	}
	for _, row := range rows[start:end] {
		for i := 0; i < colCount && i < len(row); i++ {
			cell := strings.TrimSpace(row[i])
			row[i] = cell
			if len(cell) > widths[i] {
				widths[i] = len(cell)
			}
		}
	}

	sep := "+"
	for _, w := range widths {
		sep += strings.Repeat("-", w+2) + "+"
	}

	fmt.Print("\033[1;36m" + sep + "\033[0m\r\n")
	fmt.Print("\033[1;36m|\033[0m")
	for i, h := range headers {
		fmt.Printf(" \033[1;33m%-*s\033[0m \033[1;36m|\033[0m", widths[i], h)
	}
	fmt.Print("\r\n\033[1;36m" + sep + "\033[0m\r\n")

	for _, row := range rows[start:end] {
		fmt.Print("\033[1;36m|\033[0m")
		for i := 0; i < colCount; i++ {
			val := ""
			if i < len(row) {
				val = row[i]
			}
			if val == "NULL" {
				fmt.Printf(" \033[1;31m%-*s\033[0m \033[1;36m|\033[0m", widths[i], val)
			} else {
				fmt.Printf(" %-*s \033[1;36m|\033[0m", widths[i], val)
			}
		}
		fmt.Print("\r\n")
	}
	fmt.Print("\033[1;36m" + sep + "\033[0m\r\n")
	fmt.Printf("\033[1;32mTotal Records: %d | Columns: %d\033[0m\r\n", len(rows), colCount)
}
