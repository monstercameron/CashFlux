// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Decimal writes a whole number of small steps as the number it stands for: 1_960_000_000
// hundred-millionths are "19.6". Nothing is rounded, only zeros at the end are left out.
func Decimal(value int64, places int) string {
	text := money.Group(money.FormatMinor(value, places))
	if places > 0 {
		text = strings.TrimSuffix(strings.TrimRight(text, "0"), ".")
	}
	if positive, negative := strings.CutPrefix(text, "-"); negative {
		return "\u2212" + positive
	}
	return text
}

// CountText writes how many there are of something: 2000 is "2,000".
func CountText(n int) string { return Decimal(int64(n), 0) }

// Count is a message's value for how many there are of something. Use it in place of i18n.Int, which
// writes 2000 without a separator. That one is for years, and for numbers that name something.
func Count(name string, n int) i18n.Arg { return i18n.Str(name, CountText(n)) }

// Plural is a message in the words for how many there are, with that number as {count}.
func Plural(ctx context.Context, key string, n int, args ...i18n.Arg) string {
	return i18n.Plural(ctx, key, float64(n), append(args, Count("count", n))...)
}

// PercentMark is the percent suffix for the active language: "%" in English, " %" in Spanish.
func PercentMark() string {
	if Language() == "es" {
		return " %"
	}
	return "%"
}

// Percent writes hundredths of a percent: 1200 is "12%", 310 is "3.1%".
func Percent(hundredths int) string { return Decimal(int64(hundredths), 2) + PercentMark() }

// ratePlaces are the decimals of a rate in percent. Mortgages are offered at 6.875%.
const ratePlaces = 4

// RateText writes a share of one in percent, such as an interest rate: "7.4%", "6.875%". What goes
// beyond four decimals is rounded.
func RateText(r money.Rate) string { return rounded(r, ratePlaces, 2) + PercentMark() }

// maxExchangePlaces ends the search for digits in a rate that is almost zero.
const maxExchangePlaces = 12

// ExchangeText writes what one unit of a currency is worth in another: "1.08", "0.9259". A small
// rate gets more decimals, so that it keeps four digits: "0.006711".
func ExchangeText(r money.Rate) string {
	places := ratePlaces
	for places < maxExchangePlaces {
		if digits, err := r.Of(powerOfTen(places), money.RoundTowardZero); err != nil || digits >= 1000 || digits <= -1000 {
			break
		}
		places++
	}
	return rounded(r, places, 0)
}

// rounded writes a rate times ten to the power of shift. A rate too large for its decimals loses
// them, and one that fits no number at all says so.
func rounded(r money.Rate, places, shift int) string {
	for ; places >= 0; places-- {
		if steps, err := r.Of(powerOfTen(places+shift), money.RoundHalfAwayFromZero); err == nil {
			return Decimal(steps, places)
		}
	}
	if r.Sign() < 0 {
		return "< " + Decimal(math.MinInt64, 0)
	}
	return "> " + Decimal(math.MaxInt64, 0)
}

func powerOfTen(n int) int64 {
	power := int64(1)
	for range n {
		power *= 10
	}
	return power
}

// Months writes a length of time given in tenths of a month: "2.3 months", "1 month". From ten
// months on the tenths no longer matter and are left out; they are never rounded up, because the
// text says how long money lasts.
func Months(ctx context.Context, tenths int64) string {
	if tenths < 10 {
		return i18n.T(ctx, "web.months.none")
	}
	if tenths >= 100 {
		tenths -= tenths % 10
	}
	return i18n.Plural(ctx, "web.months", float64(tenths)/10, i18n.Str("count", Decimal(tenths, 1)))
}

// Bytes writes the size of a file: "3.2 GB", "41 MB". Below ten it has one decimal.
func Bytes(ctx context.Context, n int64) string {
	if n < 1000 {
		return i18n.Plural(ctx, "web.bytes.byte", float64(n), i18n.Str("size", Decimal(n, 0)))
	}
	unit := int64(1000)
	for _, name := range []string{"kilo", "mega", "giga"} {
		if size := inUnits(n, unit); size < 10_000 {
			return i18n.T(ctx, "web.bytes."+name, i18n.Str("size", Decimal(size, 1)))
		}
		unit *= 1000
	}
	return i18n.T(ctx, "web.bytes.tera", i18n.Str("size", Decimal(inUnits(n, unit), 1)))
}

// inUnits returns n in tenths of a unit: rounded to a tenth below ten units, and to a whole unit
// above.
func inUnits(n, unit int64) int64 {
	step := unit / 10
	if n >= 10*unit-step/2 {
		step = unit
	}
	size := n / step
	if n%step >= step/2 {
		size++
	}
	return size * (step / (unit / 10))
}

// Clock writes a time of day: "2:05 PM", or "14:05" in the languages that count to 24.
func Clock(_ context.Context, at time.Time) string { return DateText(at, TimeOfDay) }

// Moment writes when something happened: "2:24 PM" today, "yesterday, 2:24 PM" or
// "Dec 3, 2:24 PM" before. Both come from the kernel, in the household's time zone.
func Moment(ctx context.Context, at, today time.Time) string {
	day, now := dateOf(at), dateOf(today)
	if day.Equal(now) {
		return Clock(ctx, at)
	}
	return i18n.T(ctx, "web.moment", i18n.Str("day", DayAlone(ctx, day, now)), i18n.Str("time", Clock(ctx, at)))
}

// dateOf returns the date of a moment as a day without a time zone, so that days are 24 hours apart
// where clocks change too.
func dateOf(at time.Time) time.Time {
	year, month, day := at.Date()
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

// ShortMonth writes a month in three letters, for the scale of a chart: "Jan".
func ShortMonth(day time.Time) string { return DateText(day, MonthShort) }

// ValueText writes a value the kernel returned without saying what kind it is, such as a field
// before and after a change: amounts in full, days with their year, yes and no. A money.Rate is
// taken for a share and written in percent; for an exchange rate use ExchangeText.
func ValueText(ctx context.Context, value any) string {
	switch v := value.(type) {
	case nil:
		return i18n.T(ctx, "web.value.none")
	case string:
		if v == "" {
			return i18n.T(ctx, "web.value.none")
		}
		return v
	case bool:
		if v {
			return i18n.T(ctx, "web.form.yes")
		}
		return i18n.T(ctx, "web.form.no")
	case int:
		return Decimal(int64(v), 0)
	case int64:
		return Decimal(v, 0)
	case money.Money:
		return FullAmount(v)
	case kernel.Total:
		if len(v.Missing) == 0 {
			return FullAmount(v.Amount)
		}
		return FullAmount(v.Amount) + " " + i18n.T(ctx, "web.total.missing", i18n.Str("currencies", strings.Join(v.Missing, ", ")))
	case money.Rate:
		return RateText(v)
	case time.Time:
		return wholeDate(DateText(v, DayFull))
	case []string:
		return ValueText(ctx, strings.Join(v, ", "))
	}
	return fmt.Sprint(value)
}

// Together are the currencies of several lists, each once and in order, such as those without an exchange rate.
func Together(lists ...[]string) []string {
	return slices.Compact(slices.Sorted(slices.Values(slices.Concat(lists...))))
}
