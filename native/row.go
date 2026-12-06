package main

import "time"

func sameDay(a, b int64) bool {
	x, y := time.UnixMilli(a), time.UnixMilli(b)
	return x.YearDay() == y.YearDay() && x.Year() == y.Year()
}
