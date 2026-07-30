package storage

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/maxzanoga/gputils/internal/gpu"
	_ "modernc.org/sqlite"
)

type Store struct {
	db *sql.DB
}

const schema = `
CREATE TABLE IF NOT EXISTS gpu_samples (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    ts            INTEGER NOT NULL,
    gpu_index     INTEGER NOT NULL,
    uuid          TEXT    NOT NULL,
    name          TEXT    NOT NULL,
    util_gpu      INTEGER NOT NULL,
    util_mem      INTEGER NOT NULL,
    mem_used_mb   INTEGER NOT NULL,
    mem_total_mb  INTEGER NOT NULL,
    temp_c        INTEGER NOT NULL,
    power_usage_w INTEGER NOT NULL,
    power_limit_w INTEGER NOT NULL,
    power_min_w   INTEGER NOT NULL,
    power_max_w   INTEGER NOT NULL,
    fan_avg_pct   INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_samples_ts     ON gpu_samples(ts);
CREATE INDEX IF NOT EXISTS idx_samples_gpu_ts ON gpu_samples(gpu_index, ts);
CREATE INDEX IF NOT EXISTS idx_samples_gpu_id ON gpu_samples(gpu_index, id);
`

const MaxPointsPerSeries = 5000

var allowedMetrics = map[string]string{
	"util_gpu":      "util_gpu",
	"util_mem":      "util_mem",
	"temp_c":        "temp_c",
	"power_usage_w": "power_usage_w",
	"power_limit_w": "power_limit_w",
	"mem_used_mb":   "mem_used_mb",
	"fan_avg_pct":   "fan_avg_pct",
}

func Open(path string) (*Store, error) {
	dsn := path + "?_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=busy_timeout(5000)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("storage: open %s: %w", path, err)
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("storage: schema: %w", err)
	}
	return &Store{db: db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

func fanAvg(fans []gpu.FanInfo) int {
	if len(fans) == 0 {
		return 0
	}
	sum := 0
	for _, f := range fans {
		sum += f.SpeedPct
	}
	return sum / len(fans)
}

func (s *Store) Insert(ctx context.Context, ts int64, snaps []gpu.Snapshot) error {
	if len(snaps) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	stmt, err := tx.PrepareContext(ctx, `INSERT INTO gpu_samples
(ts, gpu_index, uuid, name, util_gpu, util_mem, mem_used_mb, mem_total_mb, temp_c,
 power_usage_w, power_limit_w, power_min_w, power_max_w, fan_avg_pct)
VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)`)
	if err != nil {
		tx.Rollback()
		return err
	}
	defer stmt.Close()
	for _, g := range snaps {
		if _, err := stmt.ExecContext(ctx,
			ts, g.Index, g.UUID, g.Name,
			g.Stats.UtilGPUPct, g.Stats.UtilMemPct,
			g.Stats.MemUsedMB, g.Stats.MemTotalMB, g.Stats.TempC,
			g.Power.UsageW, g.Power.LimitW, g.Power.MinLimitW, g.Power.MaxLimitW,
			fanAvg(g.Fans),
		); err != nil {
			tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) Cleanup(ctx context.Context, olderThan int64) (int64, error) {
	r, err := s.db.ExecContext(ctx, `DELETE FROM gpu_samples WHERE ts < ?`, olderThan)
	if err != nil {
		return 0, err
	}
	return r.RowsAffected()
}

type QueryOptions struct {
	Metric string
	GPU    *int
	From   int64
	To     int64
	Step   int64
}

type Point struct {
	TS    int64   `json:"ts"`
	Value float64 `json:"value"`
}

type Series struct {
	GPU    int     `json:"gpu"`
	Name   string  `json:"name"`
	Points []Point `json:"points"`
}

type QueryResult struct {
	Metric string   `json:"metric"`
	From   int64    `json:"from"`
	To     int64    `json:"to"`
	Step   int64    `json:"step"`
	Series []Series `json:"series"`
}

func AutoStep(rangeSeconds int64) int64 {
	switch {
	case rangeSeconds <= 15*60:
		return 10
	case rangeSeconds <= 60*60:
		return 30
	case rangeSeconds <= 6*60*60:
		return 120
	case rangeSeconds <= 24*60*60:
		return 300
	default:
		return 1800
	}
}

func (s *Store) Query(ctx context.Context, opts QueryOptions) (*QueryResult, error) {
	col, ok := allowedMetrics[opts.Metric]
	if !ok {
		return nil, fmt.Errorf("storage: unknown metric %q", opts.Metric)
	}
	if opts.To == 0 {
		opts.To = time.Now().Unix()
	}
	if opts.From == 0 || opts.From >= opts.To {
		opts.From = opts.To - 3600
	}
	span := opts.To - opts.From
	if minStep := AutoStep(span); opts.Step < minStep {
		opts.Step = minStep
	}
	if opts.Step*MaxPointsPerSeries < span {
		opts.Step = span/MaxPointsPerSeries + 1
	}

	var (
		args []any
		sb   strings.Builder
	)
	sb.WriteString("SELECT (ts/?)*? AS bucket, gpu_index, AVG(")
	sb.WriteString(col)
	sb.WriteString(") FROM gpu_samples WHERE ts >= ? AND ts <= ?")
	args = append(args, opts.Step, opts.Step, opts.From, opts.To)
	if opts.GPU != nil {
		sb.WriteString(" AND gpu_index = ?")
		args = append(args, *opts.GPU)
	}
	sb.WriteString(" GROUP BY bucket, gpu_index ORDER BY gpu_index, bucket")

	rows, err := s.db.QueryContext(ctx, sb.String(), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	seriesByGPU := map[int]*Series{}
	for rows.Next() {
		var bucket int64
		var idx int
		var val float64
		if err := rows.Scan(&bucket, &idx, &val); err != nil {
			return nil, err
		}
		ser, ok := seriesByGPU[idx]
		if !ok {
			ser = &Series{GPU: idx}
			seriesByGPU[idx] = ser
		}
		ser.Points = append(ser.Points, Point{TS: bucket, Value: val})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	nameRows, err := s.db.QueryContext(ctx,
		`SELECT gpu_index, name FROM gpu_samples WHERE id IN
		 (SELECT MAX(id) FROM gpu_samples WHERE ts >= ? AND ts <= ? GROUP BY gpu_index)`,
		opts.From, opts.To)
	if err == nil {
		for nameRows.Next() {
			var idx int
			var name string
			if err := nameRows.Scan(&idx, &name); err == nil {
				if ser, ok := seriesByGPU[idx]; ok {
					ser.Name = name
				}
			}
		}
		nameRows.Close()
	}

	out := &QueryResult{
		Metric: opts.Metric,
		From:   opts.From,
		To:     opts.To,
		Step:   opts.Step,
	}
	for _, ser := range seriesByGPU {
		out.Series = append(out.Series, *ser)
	}
	return out, nil
}

func ValidMetric(m string) bool {
	_, ok := allowedMetrics[m]
	return ok
}
