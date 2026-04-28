package js

import (
	"fmt"
	"testing"
	"testing/quick"
)

func runTableMutation(vmRunner func(string) (string, error), op string, idx int) (string, error) {
	script := fmt.Sprintf(`(() => { try { %s(%d); return "ok"; } catch (e) { return e.name; } })()`, op, idx)
	return vmRunner(script)
}

func runValue(vmRunner func(string) (string, error), expr string) (int, error) {
	v, err := vmRunner(expr)
	if err != nil {
		return 0, err
	}
	var out int
	_, err = fmt.Sscanf(v, "%d", &out)
	return out, err
}

func TestPropertyTableRowOpsMatchModel(t *testing.T) {
	cfg := &quick.Config{MaxCount: 80}
	prop := func(ops []uint8) bool {
		js := newExpandedTestJS(t)
		defer js.Stop()

		run := func(s string) (string, error) {
			v, err := js.Runtime.RunString(s)
			if err != nil {
				return "", err
			}
			return v.String(), nil
		}

		if _, err := run(`var table = document.createElement("table");`); err != nil {
			return false
		}

		modelLen := 0
		for i, op := range ops {
			if i > 120 {
				break
			}
			action := op % 4
			base := int(op >> 2)
			switch action {
			case 0:
				res, err := runTableMutation(run, "table.insertRow", -1)
				if err != nil || res != "ok" {
					return false
				}
				modelLen++
			case 1:
				idx := -1
				if base%5 != 0 {
					idx = base % (modelLen + 3)
				}
				res, err := runTableMutation(run, "table.insertRow", idx)
				if err != nil {
					return false
				}
				shouldSucceed := idx == -1 || (idx >= 0 && idx <= modelLen)
				if shouldSucceed {
					if res != "ok" {
						return false
					}
					modelLen++
				} else if res != "IndexSizeError" {
					return false
				}
			case 2:
				idx := -1
				if base%5 != 0 {
					idx = base % (modelLen + 3)
				}
				res, err := runTableMutation(run, "table.deleteRow", idx)
				if err != nil {
					return false
				}
				shouldSucceed := (idx == -1 && modelLen > 0) || (idx >= 0 && idx < modelLen)
				if shouldSucceed {
					if res != "ok" {
						return false
					}
					modelLen--
				} else if res != "IndexSizeError" {
					return false
				}
			case 3:
				// No-op mutation branch; still check invariants.
			}

			got, err := runValue(run, `String(table.rows.length)`)
			if err != nil || got != modelLen {
				return false
			}
		}
		return true
	}

	if err := quick.Check(prop, cfg); err != nil {
		t.Fatalf("property check failed: %v", err)
	}
}

func TestPropertyTableCellOpsMatchModel(t *testing.T) {
	cfg := &quick.Config{MaxCount: 80}
	prop := func(ops []uint8) bool {
		js := newExpandedTestJS(t)
		defer js.Stop()

		run := func(s string) (string, error) {
			v, err := js.Runtime.RunString(s)
			if err != nil {
				return "", err
			}
			return v.String(), nil
		}

		if _, err := run(`var row = document.createElement("tr");`); err != nil {
			return false
		}

		modelLen := 0
		for i, op := range ops {
			if i > 120 {
				break
			}
			action := op % 4
			base := int(op >> 2)
			switch action {
			case 0:
				res, err := runTableMutation(run, "row.insertCell", -1)
				if err != nil || res != "ok" {
					return false
				}
				modelLen++
			case 1:
				idx := -1
				if base%5 != 0 {
					idx = base % (modelLen + 3)
				}
				res, err := runTableMutation(run, "row.insertCell", idx)
				if err != nil {
					return false
				}
				shouldSucceed := idx == -1 || (idx >= 0 && idx <= modelLen)
				if shouldSucceed {
					if res != "ok" {
						return false
					}
					modelLen++
				} else if res != "IndexSizeError" {
					return false
				}
			case 2:
				idx := -1
				if base%5 != 0 {
					idx = base % (modelLen + 3)
				}
				res, err := runTableMutation(run, "row.deleteCell", idx)
				if err != nil {
					return false
				}
				shouldSucceed := (idx == -1 && modelLen > 0) || (idx >= 0 && idx < modelLen)
				if shouldSucceed {
					if res != "ok" {
						return false
					}
					modelLen--
				} else if res != "IndexSizeError" {
					return false
				}
			case 3:
				// No-op mutation branch; still check invariants.
			}

			got, err := runValue(run, `String(row.cells.length)`)
			if err != nil || got != modelLen {
				return false
			}
		}
		return true
	}

	if err := quick.Check(prop, cfg); err != nil {
		t.Fatalf("property check failed: %v", err)
	}
}
