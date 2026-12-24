package units

import (
	"encoding/json"
	"math"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"pwb/internal/core"
)

// One reading of the views counts them by day and source, by device, by referrer and by visitor.
const countViews = `WITH v AS (
		SELECT (timestamp AT TIME ZONE 'UTC')::date AS day, source, device_type, referrer, ip_hash FROM pwb_pwbunitview WHERE pwb_unit_id = $1 AND timestamp >= $2),
	g AS MATERIALIZED (
		SELECT grouping(day, device_type, referrer, ip_hash) AS k, day, source, device_type, referrer, ip_hash, count(*) AS n
		FROM v GROUP BY GROUPING SETS ((day, source), (device_type), (referrer), (ip_hash)))
	SELECT 'day', day::text, source, n FROM g WHERE k = 7
	UNION ALL (SELECT 'device', device_type, '', n FROM g WHERE k = 11 ORDER BY n DESC, device_type)
	UNION ALL (SELECT 'referrer', referrer, '', n FROM g WHERE k = 13 AND referrer <> '' ORDER BY n DESC, referrer LIMIT 10)
	UNION ALL SELECT 'visitors', '', '', count(*) FROM g WHERE k = 14 AND ip_hash <> ''
	UNION ALL SELECT 'ever', '', '', count(*) FROM pwb_pwbunitview WHERE pwb_unit_id = $1`

// The same for the engagement rows. Lists are counted once for all rows with an equal one. Of links,
// sections and resolutions with the same count, the one that was seen last comes first.
const countEngagement = `WITH g AS MATERIALIZED (
		SELECT grouping(language, timezone, color_scheme, connection_type, screen_width, links_clicked, sections_viewed) AS k,
			language, timezone, color_scheme, connection_type, screen_width, screen_height, links_clicked, sections_viewed, count(*) AS n, max(timestamp) AS seen,
			sum(time_on_page) AS seconds, count(time_on_page) AS timed, sum(scroll_depth) AS depth, count(scroll_depth) AS scrolled,
			count(*) FILTER (WHERE pdf_downloaded) AS pdf, count(*) FILTER (WHERE email_clicked) AS email, count(*) FILTER (WHERE phone_clicked) AS phone
		FROM pwb_pwbunitengagement WHERE pwb_unit_id = $1 AND timestamp >= $2
		GROUP BY GROUPING SETS ((), (language), (timezone), (color_scheme), (connection_type), (screen_width, screen_height), (links_clicked), (sections_viewed))),
	items AS (
		SELECT 'link' AS what, seen, n, x.v, x.i FROM g, jsonb_array_elements(CASE WHEN jsonb_typeof(links_clicked) = 'array' THEN links_clicked ELSE '[]' END) WITH ORDINALITY x(v, i) WHERE k = 125
		UNION ALL
		SELECT 'section', seen, n, x.v, x.i FROM g, jsonb_array_elements(CASE WHEN jsonb_typeof(sections_viewed) = 'array' THEN sections_viewed ELSE '[]' END) WITH ORDINALITY x(v, i) WHERE k = 126),
	counted AS (SELECT what, v, sum(n) AS n, max(seen) AS seen, (array_agg(i ORDER BY seen DESC, i))[1] AS i FROM items GROUP BY what, v)
	SELECT 'total' AS what, '' AS name, ARRAY[n, seconds, timed, depth, scrolled, pdf, email, phone]::bigint[] AS n FROM g WHERE k = 127
	UNION ALL (SELECT 'language', language, ARRAY[n] FROM g WHERE k = 63 AND language <> '' ORDER BY n DESC, language LIMIT 10)
	UNION ALL (SELECT 'timezone', timezone, ARRAY[n] FROM g WHERE k = 95 AND timezone <> '' ORDER BY n DESC, timezone LIMIT 10)
	UNION ALL (SELECT 'scheme', CASE color_scheme WHEN '' THEN 'unknown' ELSE color_scheme END, ARRAY[sum(n)::bigint] FROM g WHERE k = 111 GROUP BY 2 ORDER BY sum(n) DESC, 2)
	UNION ALL (SELECT 'connection', connection_type, ARRAY[n] FROM g WHERE k = 119 AND connection_type <> '' ORDER BY n DESC, connection_type)
	UNION ALL (SELECT 'resolution', screen_width || 'x' || coalesce(screen_height::text, 'None'), ARRAY[n] FROM g WHERE k = 123 AND screen_width IS NOT NULL ORDER BY n DESC, seen DESC LIMIT 5)
	UNION ALL (SELECT what, v::text, ARRAY[n::bigint] FROM counted WHERE what = 'link' ORDER BY n DESC, seen DESC, i LIMIT 10)
	UNION ALL (SELECT what, v::text, ARRAY[n::bigint] FROM counted WHERE what = 'section' ORDER BY n DESC, seen DESC, i LIMIT 10)`

type day struct {
	Date  string `json:"date"`
	Total int64  `json:"total"`
	Web   int64  `json:"web"`
	API   int64  `json:"api"`
}

// average rounds like the first version did: halves go to the even number.
func average(sum, count *int64) any {
	if sum == nil || count == nil || *count == 0 {
		return nil
	}
	return int64(math.RoundToEven(float64(*sum) / float64(*count)))
}

func analytics(r *core.Request) error {
	id, err := owned(r)
	if err != nil {
		return err
	}
	period := int64(30)
	if query := core.ParseQuery(r.URL.RawQuery); query.Has("period") {
		if n, ok := core.WholeNumber(query.Get("period")); ok {
			period = n
		}
	}
	period = max(7, min(period, 365))
	now := time.Now().UTC()
	since := now.Add(-time.Duration(period) * 24 * time.Hour)

	b := &pgx.Batch{}
	b.Queue(countViews, id, since)
	b.Queue(countEngagement, id, since)
	results := r.App.DB.SendBatch(r.Ctx(), b)
	defer results.Close()

	var total, web, api, visitors, ever int64
	days := make([]day, period)
	for i := range days {
		days[i].Date = now.AddDate(0, 0, i+1-int(period)).Format(time.DateOnly)
	}
	devices, referrers := core.Object{}, []core.Object{}
	rows, err := results.Query()
	if err != nil {
		return err
	}
	var what, name, source string
	var n int64
	_, err = pgx.ForEachRow(rows, []any{&what, &name, &source, &n}, func() error {
		switch what {
		case "day":
			total += n
			if source == "web" {
				web += n
			} else {
				api += n
			}
			date, err := time.Parse(time.DateOnly, name)
			if err != nil {
				return err
			}
			i := int(period) - 1 - int(now.Truncate(24*time.Hour).Sub(date)/(24*time.Hour))
			if i < 0 || i >= len(days) { // the oldest day is cut off by the hour, and isn't shown
				return nil
			}
			days[i].Total += n
			if source == "web" {
				days[i].Web += n
			} else {
				days[i].API += n
			}
		case "device":
			if name == "" {
				name = "unknown"
			}
			devices = append(devices, core.Pair{Key: name, Value: n})
		case "referrer":
			referrers = append(referrers, core.Object{{Key: "referrer", Value: name}, {Key: "count", Value: n}})
		case "visitors":
			visitors = n
		case "ever":
			ever = n
		}
		return nil
	})
	if err != nil {
		return err
	}

	sums := make([]*int64, 8)
	zero := new(int64)
	for i := range sums {
		sums[i] = zero
	}
	schemes, connections := core.Object{}, core.Object{}
	lists := map[string][]core.Object{"language": {}, "timezone": {}, "resolution": {}, "link": {}, "section": {}}
	if rows, err = results.Query(); err != nil {
		return err
	}
	var counts []*int64
	_, err = pgx.ForEachRow(rows, []any{&what, &name, &counts}, func() error {
		switch what {
		case "total":
			sums = counts
		case "scheme":
			schemes = append(schemes, core.Pair{Key: name, Value: counts[0]})
		case "connection":
			connections = append(connections, core.Pair{Key: name, Value: counts[0]})
		default:
			var value any = name
			if what == "link" || what == "section" {
				decoder := json.NewDecoder(strings.NewReader(name))
				decoder.UseNumber()
				if err := decoder.Decode(&value); err != nil {
					return err
				}
			}
			lists[what] = append(lists[what], core.Object{{Key: what, Value: value}, {Key: "count", Value: counts[0]}})
		}
		counts = nil
		return nil
	})
	if err != nil {
		return err
	}
	return r.OK(core.Object{
		{Key: "total_views", Value: total},
		{Key: "unique_visitors", Value: visitors},
		{Key: "web_views", Value: web},
		{Key: "api_views", Value: api},
		{Key: "all_time_total", Value: ever},
		{Key: "period_days", Value: period},
		{Key: "views_over_time", Value: days},
		{Key: "by_source", Value: core.Object{{Key: "web", Value: web}, {Key: "api", Value: api}}},
		{Key: "by_device", Value: devices},
		{Key: "top_referrers", Value: referrers},
		{Key: "engagement", Value: core.Object{
			{Key: "total_sessions", Value: sums[0]},
			{Key: "avg_time_on_page", Value: average(sums[1], sums[2])},
			{Key: "avg_scroll_depth", Value: average(sums[3], sums[4])},
			{Key: "pdf_downloads", Value: sums[5]},
			{Key: "email_clicks", Value: sums[6]},
			{Key: "phone_clicks", Value: sums[7]},
			{Key: "top_sections", Value: lists["section"]},
			{Key: "top_links_clicked", Value: lists["link"]},
			{Key: "by_language", Value: lists["language"]},
			{Key: "by_timezone", Value: lists["timezone"]},
			{Key: "by_color_scheme", Value: schemes},
			{Key: "by_connection", Value: connections},
			{Key: "top_resolutions", Value: lists["resolution"]},
		}},
	})
}
