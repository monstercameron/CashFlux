// SPDX-License-Identifier: MIT

package dateutil

import (
	"math/rand/v2"
	"testing"
	"time"
)

func refCalendarDayUTC(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func checkSameTime(t *testing.T, label string, in, got, want time.Time) {
	t.Helper()
	if got != want || !got.Equal(want) || got.Location() != want.Location() {
		t.Fatalf("%s(%v): got %#v (%s), want %#v (%s)", label, in, got, got.Location(), want, want.Location())
	}
}

func TestCalendarDayUTCFastPathParity(t *testing.T) {
	zoneNames := []string{
		"America/New_York", "America/Los_Angeles", "America/Santiago",
		"Europe/London", "Asia/Tokyo", "Asia/Kathmandu",
		"Australia/Lord_Howe", "Pacific/Kiritimati", "Pacific/Pago_Pago",
	}
	locs := []*time.Location{
		time.UTC,
		time.Local,
		time.FixedZone("UTC-clone", 0),
		time.FixedZone("GMT+0", 0),
		time.FixedZone("UTC-5", -5*3600),
		time.FixedZone("UTC+5:30", 5*3600+1800),
		time.FixedZone("UTC+14", 14*3600),
		time.FixedZone("UTC-12", -12*3600),
	}
	for _, name := range zoneNames {
		loc, err := time.LoadLocation(name)
		if err != nil {
			t.Fatal(err)
		}
		locs = append(locs, loc)
	}

	// Edge dates including zero value, BCE/negative years, leap days, epoch, DST boundaries, and monotonic clocks.
	years := []int{-4000, -400, -4, -1, 0, 1, 1600, 1900, 1969, 1970, 1999, 2000, 2024, 2026, 2038, 2100, 2400, 9999}
	monthDays := [][2]int{{1, 1}, {2, 28}, {2, 29}, {3, 1}, {3, 8}, {4, 5}, {6, 15}, {9, 6}, {10, 25}, {11, 1}, {12, 31}}
	clocks := [][4]int{
		{0, 0, 0, 0},
		{0, 0, 0, 1},
		{0, 0, 1, 0},
		{0, 1, 0, 0},
		{1, 0, 0, 0},
		{12, 0, 0, 0},
		{23, 59, 59, 0},
		{23, 59, 59, 999_999_999},
	}

	check := func(label string, in time.Time) {
		want := refCalendarDayUTC(in)
		checkSameTime(t, label+" CalendarDayUTC", in, CalendarDayUTC(in), want)
		checkSameTime(t, label+" DayStart", in, DayStart(in), want)
	}

	check("zero", time.Time{})
	// Monotonic clock cases, including a monotonic time shifted onto exact midnight UTC.
	now := time.Now()
	check("now", now)
	check("now.UTC", now.UTC())
	utcNow := now.UTC()
	sinceMidnight := time.Duration(utcNow.Hour())*time.Hour +
		time.Duration(utcNow.Minute())*time.Minute +
		time.Duration(utcNow.Second())*time.Second +
		time.Duration(utcNow.Nanosecond())
	monoMidnight := utcNow.Add(-sinceMidnight)
	check("monotonic-midnight-utc", monoMidnight)

	for _, y := range years {
		for _, md := range monthDays {
			for _, c := range clocks {
				for _, loc := range locs {
					in := time.Date(y, time.Month(md[0]), md[1], c[0], c[1], c[2], c[3], loc)
					check("edge", in)
				}
			}
		}
	}

	// Large randomized sweep across midnight UTC, non-midnight UTC, and varied time zones.
	const samples = 200_000
	rng := rand.New(rand.NewPCG(2026_12_27, 1))
	for i := range samples {
		loc := locs[rng.IntN(len(locs))]
		var in time.Time
		switch i & 3 {
		case 0:
			// Stored midnight UTC date (common case).
			days := rng.Int64N(400_000) - 200_000
			in = time.Unix(days*86400, 0).UTC()
		case 1:
			// Arbitrary UTC timestamp with nanoseconds.
			sec := rng.Int64N(400_000*86400) - 200_000*86400
			nsec := rng.Int64N(1_000_000_000)
			in = time.Unix(sec, nsec).UTC()
		case 2:
			// Arbitrary zoned timestamp.
			sec := rng.Int64N(100_000*86400) - 50_000*86400
			nsec := rng.Int64N(1_000_000_000)
			in = time.Unix(sec, nsec).In(loc)
		case 3:
			// Midnight in a non-UTC zone (or fixed zero offset).
			y := rng.IntN(3000) - 500
			m := time.Month(rng.IntN(12) + 1)
			d := rng.IntN(31) + 1
			in = time.Date(y, m, d, 0, 0, 0, 0, loc)
		}
		check("rand", in)
	}
	// DaysBetween parity across UTC midnight, zoned, and non-midnight pairs.
	for i := range 2000 {
		a := time.Unix(rng.Int64N(200_000*86400)-100_000*86400, rng.Int64N(1_000_000_000)).In(locs[i%len(locs)])
		b := time.Unix(rng.Int64N(200_000*86400)-100_000*86400, rng.Int64N(1_000_000_000)).In(locs[(i+3)%len(locs)])
		want := int(refCalendarDayUTC(b).Sub(refCalendarDayUTC(a)).Hours()) / 24
		if got := DaysBetween(a, b); got != want {
			t.Fatalf("DaysBetween(%v, %v) = %d, want %d", a, b, got, want)
		}
	}
}

func FuzzCalendarDayUTC(f *testing.F) {
	f.Add(int64(0), int64(0), 0)
	f.Add(int64(-86400), int64(0), 0)
	f.Add(int64(1773792000), int64(0), 0)
	f.Add(int64(1773792000), int64(1), 0)
	f.Add(int64(1773792000), int64(0), -18000)
	f.Add(int64(-62135596800), int64(0), 32400)
	f.Fuzz(func(t *testing.T, sec, nsec int64, offsetSec int) {
		// Keep timestamps within valid int64 Unix range and realistic offsets.
		const maxSec = int64(100_000_000_000)
		sec %= maxSec
		nsec = ((nsec % 1_000_000_000) + 1_000_000_000) % 1_000_000_000
		offsetSec %= 14 * 3600
		var in time.Time
		if offsetSec == 0 {
			in = time.Unix(sec, nsec).UTC()
		} else {
			in = time.Unix(sec, nsec).In(time.FixedZone("fuzz", offsetSec))
		}
		want := refCalendarDayUTC(in)
		checkSameTime(t, "fuzz", in, CalendarDayUTC(in), want)
	})
}

func BenchmarkCalendarDayUTC3000(b *testing.B) {
	base := time.Date(2026, 3, 18, 0, 0, 0, 0, time.UTC)
	stored := make([]time.Time, 3000)
	for i := range stored {
		stored[i] = base.AddDate(0, 0, -i)
	}
	b.Run("old/utc-midnight", func(b *testing.B) {
		b.ReportAllocs()
		var sink time.Time
		for b.Loop() {
			for _, d := range stored {
				sink = refCalendarDayUTC(d)
			}
		}
		_ = sink
	})
	b.Run("new/utc-midnight", func(b *testing.B) {
		b.ReportAllocs()
		var sink time.Time
		for b.Loop() {
			for _, d := range stored {
				sink = CalendarDayUTC(d)
			}
		}
		_ = sink
	})
}
