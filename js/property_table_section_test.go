package js

import (
	"strconv"
	"strings"
	"testing"
	"testing/quick"
)

func TestPropertyTableSectionRowOpsMatchModel(t *testing.T) {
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

		if _, err := run(`var sec = document.createElement("tbody");`); err != nil {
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
				res, err := runTableMutation(run, "sec.insertRow", -1)
				if err != nil || res != "ok" {
					return false
				}
				modelLen++
			case 1:
				idx := -1
				if base%5 != 0 {
					idx = base % (modelLen + 3)
				}
				res, err := runTableMutation(run, "sec.insertRow", idx)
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
				res, err := runTableMutation(run, "sec.deleteRow", idx)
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
				// no-op branch
			}

			got, err := runValue(run, `String(sec.rows.length)`)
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

func TestPropertyTableCaptionHeadFootStateMachine(t *testing.T) {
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

		hasCap, hasHead, hasFoot := false, false, false

		for i, op := range ops {
			if i > 160 {
				break
			}
			switch op % 6 {
			case 0:
				ok, err := run(`(function(){var a=table.createCaption(); var b=table.createCaption(); return a===b;})()`)
				if err != nil || ok != "true" {
					return false
				}
				hasCap = true
			case 1:
				if _, err := run(`table.deleteCaption(); "ok"`); err != nil {
					return false
				}
				hasCap = false
			case 2:
				ok, err := run(`(function(){var a=table.createTHead(); var b=table.createTHead(); return a===b;})()`)
				if err != nil || ok != "true" {
					return false
				}
				hasHead = true
			case 3:
				if _, err := run(`table.deleteTHead(); "ok"`); err != nil {
					return false
				}
				hasHead = false
			case 4:
				ok, err := run(`(function(){var a=table.createTFoot(); var b=table.createTFoot(); return a===b;})()`)
				if err != nil || ok != "true" {
					return false
				}
				hasFoot = true
			case 5:
				if _, err := run(`table.deleteTFoot(); "ok"`); err != nil {
					return false
				}
				hasFoot = false
			}

			state, err := run(`(function(){
				var cap=0,head=0,foot=0;
				for (var i=0;i<table.children.length;i++){
					var n=table.children[i].nodeName.toLowerCase();
					if(n==="caption")cap++;
					if(n==="thead")head++;
					if(n==="tfoot")foot++;
				}
				return [table.caption!==null,table.tHead!==null,table.tFoot!==null,cap,head,foot].join(",");
			})()`)
			if err != nil {
				return false
			}

			parts := strings.Split(state, ",")
			if len(parts) != 6 {
				return false
			}

			capN, err := strconv.Atoi(parts[3])
			if err != nil {
				return false
			}
			headN, err := strconv.Atoi(parts[4])
			if err != nil {
				return false
			}
			footN, err := strconv.Atoi(parts[5])
			if err != nil {
				return false
			}

			capB := parts[0]
			headB := parts[1]
			footB := parts[2]
			if (capB == "true") != hasCap || (headB == "true") != hasHead || (footB == "true") != hasFoot {
				return false
			}
			if capN > 1 || headN > 1 || footN > 1 {
				return false
			}
			if hasCap && capN != 1 || !hasCap && capN != 0 {
				return false
			}
			if hasHead && headN != 1 || !hasHead && headN != 0 {
				return false
			}
			if hasFoot && footN != 1 || !hasFoot && footN != 0 {
				return false
			}
		}
		return true
	}

	if err := quick.Check(prop, cfg); err != nil {
		t.Fatalf("property check failed: %v", err)
	}
}
