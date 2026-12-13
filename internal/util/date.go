package util

import (
	"time"
	_ "time/tzdata" // embed tz database so Asia/Tokyo works on distroless
)

var jst = mustLoadJST()

func mustLoadJST() *time.Location {
	loc, err := time.LoadLocation("Asia/Tokyo")
	if err != nil {
		return time.FixedZone("JST", 9*60*60)
	}
	return loc
}

// JST returns the Asia/Tokyo location.
func JST() *time.Location { return jst }

// CycleDate returns the daily cycle identifier (YYYY-MM-DD) using JST 12:00 as the day boundary.
// 12:00 JST on 2026-12-13 through 11:59:59 JST on 2026-12-14 all belong to "2026-12-13".
func CycleDate(now time.Time) string {
	return now.In(jst).Add(-12 * time.Hour).Format("2006-01-02")
}
