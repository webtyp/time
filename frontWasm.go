//go:build wasm

package time

import (
	"webtyp.com/js"

	. "webtyp.com/fmt"
)

func init() {
	provider = &timeClient{
		dateCtor: js.Global().Get("Date"),
	}
}

// timeClient implements timeProvider for WASM/JS environments using the JavaScript Date API.
type timeClient struct {
	dateCtor js.Value
}

func (tc *timeClient) UnixNano() int64 {
	jsDate := tc.dateCtor.New()
	msTimestamp := jsDate.Call("getTime").Float()
	return int64(msTimestamp) * int64(Millisecond)
}

// utcISO is the raw UTC ISO string, with no offset applied.
func (tc *timeClient) utcISO(u Unix) string {
	return tc.dateCtor.New(float64(u) * 1000).Call("toISOString").String()
}

func (tc *timeClient) FormatISO8601(u Unix) string { return tc.utcISO(u)[0:19] + "Z" }
func (tc *timeClient) FormatCompact(u Unix) string {
	iso := tc.utcISO(u) // YYYY-MM-DDTHH:mm:ss.sssZ
	return iso[0:4] + iso[5:7] + iso[8:10] + iso[11:13] + iso[14:16] + iso[17:19]
}

func (tc *timeClient) ParseDateUTC(dateStr string) (Unix, error) {
	if len(dateStr) != 10 || dateStr[4] != '-' || dateStr[7] != '-' {
		return 0, Errf("invalid date format: %s (expected YYYY-MM-DD)", dateStr)
	}
	jsDate := tc.dateCtor.New(dateStr + "T00:00:00Z")
	if jsDate.Call("toString").String() == "Invalid Date" {
		return 0, Errf("invalid date format: %s", dateStr)
	}
	year := jsDate.Call("getUTCFullYear").Int()
	month := jsDate.Call("getUTCMonth").Int() + 1
	day := jsDate.Call("getUTCDate").Int()
	expected := Sprintf("%04d-%02d-%02d", year, month, day)
	if expected != dateStr {
		return 0, Errf("invalid date: %s (auto-corrected to %s)", dateStr, expected)
	}
	return Unix(int64(jsDate.Call("getTime").Float()) / 1000), nil
}

func (tc *timeClient) ParseTime(timeStr string) (int16, error) {
	return parseTime(timeStr)
}

// zoneOffset resolves the zone through the browser's Intl database at the instant u — never the browser's own
// offset unless name is "" (MachineZone). An unknown name is an error, never UTC.
func (tc *timeClient) zoneOffset(name string, u Unix) (int, error) {
	if name == "" {
		name = tc.machineZoneName()
	}
	off, ok := zoneOffsetSec(int64(u), name)
	if !ok {
		return 0, ErrUnknownZone
	}
	return int(off), nil
}

// machineZoneName is the visitor's zone as the browser reports it ("America/Santiago").
func (tc *timeClient) machineZoneName() string {
	return js.Global().Get("Intl").Get("DateTimeFormat").New().Call("resolvedOptions").Get("timeZone").String()
}

// zoneOffsetSec is tz's UTC offset in seconds at the instant utcSec: the zone's
// wall clock at that instant (from Intl), read as UTC, minus the instant.
// ok is false when tz is not a zone the runtime knows (Intl throws RangeError).
func zoneOffsetSec(utcSec int64, tz string) (offset int64, ok bool) {
	defer func() {
		if recover() != nil {
			offset, ok = 0, false
		}
	}()
	opts := js.Global().Get("Object").New()
	opts.Set("timeZone", tz)
	opts.Set("hourCycle", "h23")
	for _, field := range [...]string{"year", "month", "day", "hour", "minute", "second"} {
		opts.Set(field, "numeric")
	}
	fmtr := js.Global().Get("Intl").Get("DateTimeFormat").New("en-US", opts)
	parts := fmtr.Call("formatToParts", js.Global().Get("Date").New(float64(utcSec)*1000))

	var y, mo, d, h, mi, sec int
	number := js.Global().Get("Number")
	for i := 0; i < parts.Length(); i++ {
		p := parts.Index(i)
		v := number.Invoke(p.Get("value")).Int()
		switch p.Get("type").String() {
		case "year":
			y = v
		case "month":
			mo = v
		case "day":
			d = v
		case "hour":
			h = v
		case "minute":
			mi = v
		case "second":
			sec = v
		}
	}
	wallMs := js.Global().Get("Date").Call("UTC", y, mo-1, d, h, mi, sec).Float()
	return int64(wallMs/1000) - utcSec, true
}

type wasmTimer struct {
	id     js.Value
	active bool
	jsFunc js.Func
	f      func()
}

func (wt *wasmTimer) Stop() bool {
	if !wt.active {
		return false
	}
	js.Global().Call("clearTimeout", wt.id)
	wt.active = false
	wt.jsFunc.Release()
	return true
}

func (wt *wasmTimer) Fire() {
	if !wt.active {
		return
	}
	wt.active = false
	wt.jsFunc.Release()
	if wt.f != nil {
		wt.f()
	}
}

func (tc *timeClient) AfterFunc(milliseconds int, f func()) Timer {
	wt := &wasmTimer{
		active: true,
		f:      f,
	}
	wt.jsFunc = js.FuncOf(func(this js.Value, args []js.Value) any {
		wt.Fire()
		return nil
	})
	wt.id = js.Global().Call("setTimeout", wt.jsFunc, milliseconds)
	return wt
}
