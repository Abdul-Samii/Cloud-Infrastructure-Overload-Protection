package main

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"overload/internal/baseline"
)

const columns = "id,phase,class,scheduled_us,sent_us,deadline_us,received_us,admitted_us,start_us,finish_us,wait_estimate_us,service_estimate_us,busy_us,queue_depth,ipc_us,http_status,reason,canceled,outcome,policy_reply,snapshot_depth,remaining_us,policy_sent_us,wait_error_us"

func number(n int64) string {
	if n < 0 {
		return ""
	}
	return strconv.FormatInt(n, 10)
}
func offset(d time.Duration) string {
	if d < 0 {
		return ""
	}
	return number(d.Microseconds())
}

func (r row) fields() []string {
	s := []string{strconv.FormatUint(r.id, 10), r.phase, r.class, offset(r.scheduled), offset(r.sent), offset(r.deadline), offset(r.received),
		"", "", "", "", "", "", "", "", "", "", "", r.outcome, "", "", "", "", ""}
	if r.status != 0 {
		s[15] = strconv.Itoa(r.status)
	}
	e := r.event
	if e.ID != 0 {
		s[7], s[8], s[9] = number(e.Admitted), number(e.Start), number(e.Finish)
		if e.Start >= 0 {
			s[12] = number(e.Busy)
		}
		if e.ServiceEstimate > 0 {
			s[10], s[11], s[14] = number(e.WaitEstimate), number(e.ServiceEstimate), number(e.IPC)
			s[19], s[20], s[21], s[22] = e.Decision, strconv.Itoa(e.SnapshotDepth), number(e.Remaining), number(e.Sent)
			if e.Start >= 0 {
				s[23] = strconv.FormatInt(e.Start-e.Admitted-e.WaitEstimate, 10)
			}
		}
		s[13] = strconv.Itoa(e.Depth)
		s[16], s[17] = e.Reason, strconv.FormatBool(e.Reason == "CANCELED")
	}
	return s
}

func reconcile(rows []row, r baseline.Report) (map[string]int, []string) {
	counts := map[string]int{}
	reasons := []string{}
	badIDs, missing, badOutcome := false, false, false
	for _, e := range r.Events {
		if e.ID == 0 || e.ID > uint64(len(rows)) {
			badIDs = true
			continue
		}
		row := &rows[e.ID-1]
		if row.event.ID != 0 || row.class != e.Class || row.id != e.ID || row.sent < 0 {
			badIDs = true
		}
		if r.Config.Live() && e.Admitted >= 0 {
			expected := "ACCEPT"
			if r.Config.Policy == "D" {
				expected = "ECHO"
			}
			if e.Decision != expected || e.SnapshotDepth >= r.Config.Capacity {
				badOutcome = true
			}
		}
		row.event = e
	}
	for i := range rows {
		row := &rows[i]
		counts[row.outcome]++
		if row.sent >= 0 && row.event.ID == 0 {
			missing = true
		}
		switch row.outcome {
		case "generator_miss":
			badOutcome = badOutcome || row.sent >= 0
		case "on_time", "late":
			badOutcome = badOutcome || row.event.Reason != "OK"
		case "rejected":
			switch row.event.Reason {
			case "FULL", "LATE", "EXPIRED":
			default:
				badOutcome = true
			}
		case "bridge_error":
			badOutcome = true
		case "timeout", "canceled":
		default:
			badOutcome = true
		}
		if row.id != uint64(i+1) {
			badIDs = true
		}
	}
	if r.BridgeError != "" {
		reasons = append(reasons, "policy failure: "+r.BridgeError)
	}
	if badIDs {
		reasons = append(reasons, "duplicate, unexpected or mismatched IDs")
	}
	if missing {
		reasons = append(reasons, "missing server events")
	}
	if badOutcome {
		reasons = append(reasons, "invalid, missing or inconsistent outcomes")
	}
	if counts["generator_miss"]*100 > len(rows) {
		reasons = append(reasons, "generator misses above 1%")
	}
	if r.PeakWaiting > r.Config.Capacity || r.PeakRunning > r.Config.Workers {
		reasons = append(reasons, "capacity exceeded")
	}
	return counts, reasons
}

func writeRows(path string, rows []row) (err error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
	}()
	w := csv.NewWriter(f)
	if err = w.Write(strings.Split(columns, ",")); err != nil {
		return err
	}
	for _, r := range rows {
		if err = w.Write(r.fields()); err != nil {
			return err
		}
	}
	w.Flush()
	return w.Error()
}

func save(c config, info baseline.Info, rows []row, r baseline.Report, elapsed time.Duration, failure string) error {
	counts, reasons := reconcile(rows, r)
	if failure != "" {
		reasons = append(reasons, failure)
	}
	state := "complete"
	if len(reasons) > 0 {
		state = "invalid"
	}
	if err := writeRows(filepath.Join(c.out, "requests.csv"), rows); err != nil {
		return err
	}
	measured := map[string]int{}
	for _, row := range rows {
		if row.phase == "measure" {
			measured[row.outcome]++
		}
	}
	limits := map[string]any{
		"workers":           r.Config.Workers,
		"capacity":          r.Config.Capacity,
		"clients":           c.concurrency,
		"budget_ms":         c.budget,
		"lag_limit_us":      lagLimit.Microseconds(),
		"memory_bytes":      nil,
		"visible_cpus":      r.Build.CPUs,
		"server_gomaxprocs": r.Build.Procs,
	}
	mode := "none"
	digests := map[string]string{"load": info.SHA256, "server": r.Build.SHA256}
	estimator := map[string]any{"mode": "none"}
	if r.Config.Live() {
		mode = map[string]string{"C": "stream", "D": "echo"}[r.Config.Policy]
		digests["child"] = r.PolicyDigest
		limits["ipc_timeout_us"] = r.Settings.TimeoutUS
		estimator = map[string]any{"mode": "class_ewma", "scale_percent": r.Settings.ScalePercent, "alpha": 0.2, "prior_us": r.Settings.PriorUS, "margin_us": r.Settings.MarginUS}
	}
	work := "wait"
	if r.CPUUnits > 0 {
		work = "cpu"
	}
	limits["cpu_units"] = r.CPUUnits
	m := map[string]any{
		"burst_rate": c.burst, "slowdown": c.slowdown, "mixed": c.mixed,
		"run_id":                filepath.Base(c.out),
		"revision":              info.Revision,
		"machine_class":         info.Arch,
		"os":                    info.OS,
		"scenario":              "stationary",
		"hypothesis":            "smoke: reconcile offered requests under fixed capacity",
		"policy":                r.Config.Policy,
		"bridge_mode":           mode,
		"work_mode":             work,
		"exit_state":            state,
		"binary_digests":        digests,
		"toolchains":            map[string]baseline.Info{"load": info, "server": r.Build},
		"limits":                limits,
		"estimator":             estimator,
		"rate_schedule":         map[string]int{"warmup": c.rate, "measure": c.rate},
		"seed":                  c.seed,
		"warmup_us":             c.warmup * 1000000,
		"measured_us":           c.seconds * 1000000,
		"elapsed_with_drain_us": elapsed.Microseconds(),
		"invalid_reasons":       reasons,
		"offered":               len(rows),
		"outcomes":              counts,
		"measured_outcomes":     measured,
		"peak_waiting":          r.PeakWaiting,
		"peak_running":          r.PeakRunning,
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(c.out, "manifest.json"), append(data, '\n'), 0600); err != nil {
		return err
	}
	fmt.Printf("%s offered=%d outcomes=%v peak_waiting=%d peak_running=%d state=%s\n", r.Config.Policy, len(rows), counts, r.PeakWaiting, r.PeakRunning, state)
	if len(reasons) > 0 {
		return fmt.Errorf("invalid run: %s", strings.Join(reasons, ", "))
	}
	return nil
}
