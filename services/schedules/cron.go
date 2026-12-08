package schedules

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

type cronSpec struct {
	minutes  [60]bool
	hours    [24]bool
	days     [32]bool // 1..31
	months   [13]bool // 1..12
	weekdays [7]bool  // 0..6 (Sunday=0)
}

// ParseCron parses a standard 5-field cron expression: minute hour day-of-month month day-of-week.
func ParseCron(expr string) (*cronSpec, error) {
	fields := strings.Fields(strings.TrimSpace(expr))
	if len(fields) != 5 {
		return nil, fmt.Errorf("invalid cron expression %q: expected 5 fields", expr)
	}

	var spec cronSpec
	if err := parseField(fields[0], 0, 59, spec.minutes[:], false); err != nil {
		return nil, fmt.Errorf("minute field: %w", err)
	}
	if err := parseField(fields[1], 0, 23, spec.hours[:], false); err != nil {
		return nil, fmt.Errorf("hour field: %w", err)
	}
	if err := parseField(fields[2], 1, 31, spec.days[:], false); err != nil {
		return nil, fmt.Errorf("day-of-month field: %w", err)
	}
	if err := parseField(fields[3], 1, 12, spec.months[:], false); err != nil {
		return nil, fmt.Errorf("month field: %w", err)
	}
	if err := parseField(fields[4], 0, 7, spec.weekdays[:], true); err != nil {
		return nil, fmt.Errorf("day-of-week field: %w", err)
	}
	return &spec, nil
}

func parseField(field string, minVal, maxVal int, dst []bool, isWeekday bool) error {
	parts := strings.Split(field, ",")
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			return fmt.Errorf("empty token in %q", field)
		}
		step := 1
		rangePart := part
		if slashIdx := strings.IndexByte(part, '/'); slashIdx >= 0 {
			rangePart = part[:slashIdx]
			stepStr := part[slashIdx+1:]
			n, err := strconv.Atoi(stepStr)
			if err != nil || n <= 0 {
				return fmt.Errorf("invalid step %q", stepStr)
			}
			step = n
		}

		start, end := minVal, maxVal
		if rangePart != "*" {
			if dashIdx := strings.IndexByte(rangePart, '-'); dashIdx >= 0 {
				a, err1 := strconv.Atoi(rangePart[:dashIdx])
				b, err2 := strconv.Atoi(rangePart[dashIdx+1:])
				if err1 != nil || err2 != nil || a < minVal || b > maxVal || a > b {
					return fmt.Errorf("invalid range %q", rangePart)
				}
				start, end = a, b
			} else {
				a, err := strconv.Atoi(rangePart)
				if err != nil || a < minVal || a > maxVal {
					return fmt.Errorf("invalid value %q", rangePart)
				}
				start = a
				if step == 1 {
					end = a
				}
			}
		}

		for v := start; v <= end; v += step {
			idx := v
			if isWeekday && idx == 7 {
				idx = 0
			}
			dst[idx] = true
		}
	}
	return nil
}

// NextRun computes the earliest run strictly after `after` in the given timezone.
func NextRun(cronExpr string, after time.Time, loc *time.Location) (time.Time, error) {
	spec, err := ParseCron(cronExpr)
	if err != nil {
		return time.Time{}, err
	}
	if loc == nil {
		loc = time.UTC
	}

	t := after.In(loc).Truncate(time.Minute).Add(time.Minute)
	// Search up to 4 years ahead (~2.1M minutes; fast step by day/hour when mismatching).
	limit := t.AddDate(4, 0, 0)
	for t.Before(limit) {
		if !spec.months[int(t.Month())] {
			t = time.Date(t.Year(), t.Month()+1, 1, 0, 0, 0, 0, loc)
			continue
		}
		if !spec.days[t.Day()] || !spec.weekdays[int(t.Weekday())] {
			t = time.Date(t.Year(), t.Month(), t.Day()+1, 0, 0, 0, 0, loc)
			continue
		}
		if !spec.hours[t.Hour()] {
			t = time.Date(t.Year(), t.Month(), t.Day(), t.Hour()+1, 0, 0, 0, loc)
			continue
		}
		if !spec.minutes[t.Minute()] {
			t = t.Add(time.Minute)
			continue
		}
		return t.UTC(), nil
	}
	return time.Time{}, fmt.Errorf("no matching run found within 4 years for %q", cronExpr)
}
