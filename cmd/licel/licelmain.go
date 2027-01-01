package main

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/physicist2018/licelfile/v2/licelformat"
)

const (
	// zipPath разрешается относительно CWD; по умолчанию ожидаем рядом с бинарём.
	zipPath = "archive.zip"
	ncPath  = "1.nc"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	// 1. Load licel archive. Prefer ./cmd/licel/<zip>, fall back to ./<zip>.
	// 1. Load licel archive. Prefer ./<name>, fall back to ./cmd/licel/<name>.
	zipFile, err := resolveZipPath(zipPath)
	if err != nil {
		return err
	}
	lp, err := licelformat.NewLicelPackFromZip(zipFile)
	if err != nil {
		return fmt.Errorf("loading %q: %w", zipFile, err)
	}
	if len(lp.Data) == 0 {
		return fmt.Errorf("empty licel pack in %q", zipFile)
	}
	fmt.Printf("Loaded %d files from %s\n", len(lp.Data), zipFile)

	// 2. Round-trip via NetCDF3 (sanity check).
	if err := lp.SaveToNetCDF3(ncPath); err != nil {
		return fmt.Errorf("saving %q: %w", ncPath, err)
	}
	loaded, err := licelformat.LoadLicelPackFromNetCDF3(ncPath)
	if err != nil {
		return fmt.Errorf("loading %q: %w", ncPath, err)
	}
	_ = loaded

	// 3. Group files by metadata (site / coords / lasers / zenith) and pick
	//    the largest compatible group — LicelPack.Average requires strict
	//    metadata equality across all files in the window.
	grouped := groupByMetadata(lp)
	largest := pickLargestGroup(grouped)
	fmt.Printf("Compatible groups by metadata: %d (sizes: %s)\n",
		len(grouped), formatGroupSizes(grouped))
	if largest == nil {
		return fmt.Errorf("no files with identical metadata in the pack")
	}
	if dropped := len(lp.Data) - len(largest.files); dropped > 0 {
		fmt.Printf("Note: %d file(s) dropped due to incompatible metadata\n", dropped)
	}
	dt1, dt2 := groupTimeWindow(largest.files)
	var sampleSite string
	for _, lf := range largest.files {
		sampleSite = lf.MeasurementSite
		break
	}
	fmt.Printf("Using largest compatible group: site=%q size=%d files\n",
		sampleSite, len(largest.files))
	fmt.Printf("Time window: %s .. %s\n",
		dt1.Format("2006-01-02 15:04:05 UTC"),
		dt2.Format("2006-01-02 15:04:05 UTC"),
	)

	// 4. Build a sub-pack of the selected group and Average it.
	sub := &licelformat.LicelPack{Data: largest.files}
	avg, err := sub.Average(dt1, dt2,
		licelformat.WithStrategy(licelformat.AverageStrategyRecompute),
	)
	if err != nil {
		return fmt.Errorf("Average: %w", err)
	}

	// 5. Print human-readable report.
	printAverageReport(os.Stdout, avg)
	return nil
}

// metadataKey is a hashable projection of the metadata fields LicelPack.Average
// requires to match across files.
type metadataKey struct {
	Site                string
	Altitude            float64
	Longitude, Latitude float64
	Zenith              float64
	L1NShots, L1Freq    int
	L2NShots, L2Freq    int
	L3NShots, L3Freq    int
}

func keyOf(lf licelformat.LicelFile) metadataKey {
	return metadataKey{
		Site:      lf.MeasurementSite,
		Altitude:  lf.AltitudeAboveSeaLevel,
		Longitude: lf.Longitude,
		Latitude:  lf.Latitude,
		Zenith:    lf.Zenith,
		L1NShots:  lf.Laser1NShots,
		L1Freq:    lf.Laser1Freq,
		L2NShots:  lf.Laser2NShots,
		L2Freq:    lf.Laser2Freq,
		L3NShots:  lf.Laser3NShots,
		L3Freq:    lf.Laser3Freq,
	}
}

type metaGroup struct {
	key   metadataKey
	files map[string]licelformat.LicelFile
}

func groupByMetadata(lp *licelformat.LicelPack) []metaGroup {
	bucket := map[metadataKey]*metaGroup{}
	order := []metadataKey{}
	for k, lf := range lp.Data {
		mk := keyOf(lf)
		g, ok := bucket[mk]
		if !ok {
			g = &metaGroup{key: mk, files: map[string]licelformat.LicelFile{}}
			bucket[mk] = g
			order = append(order, mk)
		}
		g.files[k] = lf
	}
	out := make([]metaGroup, 0, len(order))
	for _, mk := range order {
		g := bucket[mk]
		out = append(out, metaGroup{key: mk, files: g.files})
	}
	return out
}

func pickLargestGroup(groups []metaGroup) *metaGroup {
	if len(groups) == 0 {
		return nil
	}
	best := &groups[0]
	for i := range groups[1:] {
		if len(groups[i+1].files) > len(best.files) {
			best = &groups[i+1]
		}
	}
	return best
}

func formatGroupSizes(groups []metaGroup) string {
	parts := make([]string, 0, len(groups))
	for _, g := range groups {
		parts = append(parts, fmt.Sprintf("%s=%d", g.key.Site, len(g.files)))
	}
	return strings.Join(parts, ", ")
}

func groupTimeWindow(files map[string]licelformat.LicelFile) (start, stop time.Time) {
	first := true
	for _, lf := range files {
		if first {
			start = lf.MeasurementStartTime
			stop = lf.MeasurementStopTime
			first = false
			continue
		}
		if lf.MeasurementStartTime.Before(start) {
			start = lf.MeasurementStartTime
		}
		if lf.MeasurementStopTime.After(stop) {
			stop = lf.MeasurementStopTime
		}
	}
	return start, stop
}

// resolveZipPath ищет архив сначала в ./<name>, затем в ./cmd/licel/<name>.
// Возвращает абсолютный путь к существующему файлу.
func resolveZipPath(name string) (string, error) {
	candidates := []string{name, "cmd/licel/" + name}
	for _, p := range candidates {
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	return "", fmt.Errorf("zip %q not found (looked in %v)", name, candidates)
}
