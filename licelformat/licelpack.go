package licelformat

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var licelFilenameRegex = regexp.MustCompile(`^[a-z].*\..+`)

// LicelPack — коллекция LICEL-файлов (измерений одной сессии)
type LicelPack struct {
	StartTime           time.Time            `bson:"start_time"`
	StopTime            time.Time            `bson:"stop_time"`
	Data                map[string]LicelFile `bson:"data"`
	ZipCompressionLevel int                  `bson:"-"` // 0 = default deflate, 1–9 = уровень сжатия
}

func isValidFilename(filename string) bool {
	return licelFilenameRegex.MatchString(filename)
}

// NewLicelPack — загружает файлы по glob-маске
func NewLicelPack(mask string) (*LicelPack, error) {
	pack := &LicelPack{
		Data: make(map[string]LicelFile),
	}
	files, err := filepath.Glob(mask)
	if err != nil {
		return nil, fmt.Errorf("glob %q: %w", mask, err)
	}

	for _, fname := range files {
		lf, err := LoadLicelFile(fname)
		if err != nil {
			return nil, fmt.Errorf("loading %q: %w", fname, err)
		}
		pack.Data[fname] = lf
	}

	var minStart, maxStop time.Time
	for _, lf := range pack.Data {
		if minStart.IsZero() || lf.MeasurementStartTime.Before(minStart) {
			minStart = lf.MeasurementStartTime
		}
		if lf.MeasurementStopTime.After(maxStop) {
			maxStop = lf.MeasurementStopTime
		}
	}

	pack.StartTime = minStart
	pack.StopTime = maxStop
	return pack, nil
}

// NewLicelPackFromZip — загружает файлы из zip-архива
func NewLicelPackFromZip(zipPath string) (*LicelPack, error) {
	pack := &LicelPack{
		Data: make(map[string]LicelFile),
	}
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, fmt.Errorf("opening zip %q: %w", zipPath, err)
	}
	defer zr.Close()

	for _, f := range zr.File {
		// Skip dotfiles (e.g. .DS_Store, ._* macOS metadata) that
		// sometimes ride along inside zip archives. Check every path
		// component so entries like "sub/.DS_Store" are also skipped.
		skip := false
		for _, part := range strings.Split(f.Name, "/") {
			if strings.HasPrefix(part, ".") {
				skip = true
				break
			}
		}
		if skip {
			continue
		}
		if !isValidFilename(f.Name) {
			continue
		}

		rc, err := f.Open()
		if err != nil {
			return nil, fmt.Errorf("opening %q in zip: %w", f.Name, err)
		}

		fileContent, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			return nil, fmt.Errorf("reading %q from zip: %w", f.Name, err)
		}

		lFile, err := LoadLicelFileFromReader(bytes.NewReader(fileContent))
		if err != nil {
			return nil, fmt.Errorf("parsing %q from zip: %w", f.Name, err)
		}

		fullPath := filepath.Join("/", f.Name)
		pack.Data[fullPath] = lFile

	}

	var minStart, maxStop time.Time
	for _, lf := range pack.Data {
		if minStart.IsZero() || lf.MeasurementStartTime.Before(minStart) {
			minStart = lf.MeasurementStartTime
		}
		if lf.MeasurementStopTime.After(maxStop) {
			maxStop = lf.MeasurementStopTime
		}
	}

	pack.StartTime = minStart
	pack.StopTime = maxStop

	return pack, nil
}

// Filter возвращает новый LicelPack, содержащий только файлы, удовлетворяющие условию cond.
// Исходный пак не изменяется. StartTime/StopTime пересчитываются по отфильтрованному подмножеству.
func (lp *LicelPack) Filter(cond func(lf *LicelFile) bool) LicelPack {
	result := LicelPack{
		Data:                make(map[string]LicelFile),
		ZipCompressionLevel: lp.ZipCompressionLevel,
	}
	for fname, lf := range lp.Data {
		if cond(&lf) {
			result.Data[fname] = lf
		}
	}

	var minStart, maxStop time.Time
	for _, lf := range result.Data {
		if minStart.IsZero() || lf.MeasurementStartTime.Before(minStart) {
			minStart = lf.MeasurementStartTime
		}
		if lf.MeasurementStopTime.After(maxStop) {
			maxStop = lf.MeasurementStopTime
		}
	}
	result.StartTime = minStart
	result.StopTime = maxStop
	return result
}

// FilterProfiles возвращает новый LicelPack, в котором оставлены только профили, удовлетворяющие cond.
// Файлы без подходящих профилей исключаются, NDatasets обновляется. Исходный пак не изменяется.
func (lp *LicelPack) FilterProfiles(cond func(pr *LicelProfile) bool) LicelPack {
	result := LicelPack{
		Data:                make(map[string]LicelFile),
		ZipCompressionLevel: lp.ZipCompressionLevel,
	}

	for fname, lf := range lp.Data {
		filtered := make(LicelProfilesList, 0, len(lf.Profiles))
		for i := range lf.Profiles {
			if cond(&lf.Profiles[i]) {
				filtered = append(filtered, lf.Profiles[i])
			}
		}
		if len(filtered) == 0 {
			continue
		}
		lf.Profiles = filtered
		lf.NDatasets = len(filtered)
		result.Data[fname] = lf
	}

	var minStart, maxStop time.Time
	for _, lf := range result.Data {
		if minStart.IsZero() || lf.MeasurementStartTime.Before(minStart) {
			minStart = lf.MeasurementStartTime
		}
		if lf.MeasurementStopTime.After(maxStop) {
			maxStop = lf.MeasurementStopTime
		}
	}
	result.StartTime = minStart
	result.StopTime = maxStop
	return result
}

// ToProfilesList возвращает все профили из всех файлов пакета в виде одного плоского списка.
// Исходный пак не изменяется.
func (lp *LicelPack) ToProfilesList() LicelProfilesList {
	var result LicelProfilesList
	for _, lf := range lp.Data {
		result = append(result, lf.Profiles...)
	}
	return result
}

// FilterProfilesList возвращает объединённый список профилей из всех файлов пакета, удовлетворяющих cond.
// Исходный пак не изменяется.
func (lp *LicelPack) FilterProfilesList(cond func(pr *LicelProfile) bool) LicelProfilesList {
	var result LicelProfilesList
	for _, lf := range lp.Data {
		for i := range lf.Profiles {
			if cond(&lf.Profiles[i]) {
				result = append(result, lf.Profiles[i])
			}
		}
	}
	return result
}

// SelectProfiles — выбирает профили с заданными длиной волны, типом и поляризацией из всех файлов пака.
// Передайте "" в polarization чтобы подходила любая.
func (lp *LicelPack) SelectProfiles(isPhoton bool, wavelength float64, polarization string) LicelProfilesList {
	var result LicelProfilesList
	for _, file := range lp.Data {
		profile, ok := file.SelectProfile(isPhoton, wavelength, polarization)
		if ok {
			result = append(result, profile)
		}
	}
	return result
}

// Glue склеивает аналоговый и цифровой каналы для каждого файла в паке.
// Для каждого файла вызывается LicelFile.Glue (которая возвращает пару BG + S2G),
// и если ошибок нет, полученная пара добавляется в Profiles этого файла.
// Существующие BG / S2G для той же (wvl, polarization) заменяются; если BG был,
// а парного S2G не было — S2G добавляется сразу после BG.
func (lp *LicelPack) Glue(wvl float64, h1, h2 float64, polarization string) error {
	for fname, lf := range lp.Data {
		pair, err := lf.Glue(wvl, h1, h2, polarization)
		if err != nil {
			return fmt.Errorf("%s: %w", fname, err)
		}
		bg, s2g := pair[0], pair[1]

		bgIdx := -1
		s2gIdx := -1
		for i, p := range lf.Profiles {
			if p.Wavelength != wvl || p.Polarization != polarization {
				continue
			}
			switch {
			case p.IsGlued():
				if bgIdx == -1 {
					bgIdx = i
				}
			case p.IsS2G():
				if s2gIdx == -1 {
					s2gIdx = i
				}
			}
		}

		switch {
		case bgIdx >= 0 && s2gIdx >= 0:
			lf.Profiles[bgIdx] = bg
			lf.Profiles[s2gIdx] = s2g
		case bgIdx >= 0:
			lf.Profiles[bgIdx] = bg
			lf.Profiles = append(lf.Profiles, s2g)
		default:
			lf.Profiles = append(lf.Profiles, bg, s2g)
		}
		lf.NDatasets = len(lf.Profiles)
		lp.Data[fname] = lf
	}
	return nil
}

// SetMaxDist обрезает все профили во всех файлах пака до дальности alt (метры).
func (lp *LicelPack) SetMaxDist(alt float64) error {
	for fname, licf := range lp.Data {
		if err := licf.SetMaxDist(alt); err != nil {
			return fmt.Errorf("%s: %w", fname, err)
		}
		lp.Data[fname] = licf
	}
	return nil
}

// Save — сохраняет все файлы LicelPack на диск
func (lp *LicelPack) Save() error {
	for fname, licf := range lp.Data {
		if err := licf.Save(fname); err != nil {
			return fmt.Errorf("saving %q: %w", fname, err)
		}
	}
	return nil
}

// SaveToZip — сохраняет все файлы LicelPack в zip-архив.
// Уровень сжатия задаётся полем ZipCompressionLevel: 0 — deflate по умолчанию, 1–9 — степень deflate.
func (lp *LicelPack) SaveToZip(zipPath string) error {
	file, err := os.Create(zipPath)
	if err != nil {
		return fmt.Errorf("creating zip %q: %w", zipPath, err)
	}
	defer file.Close()

	zw := zip.NewWriter(file)
	defer zw.Close()

	for fname, licf := range lp.Data {
		entryName := filepath.Base(fname)

		if lp.ZipCompressionLevel > 0 && lp.ZipCompressionLevel <= 9 {
			if err := writeCompressedEntry(zw, entryName, lp.ZipCompressionLevel, &licf); err != nil {
				return err
			}
		} else {
			w, err := zw.Create(entryName)
			if err != nil {
				return fmt.Errorf("creating zip entry %q: %w", entryName, err)
			}
			if err := licf.WriteTo(w, entryName); err != nil {
				return fmt.Errorf("writing %q to zip: %w", entryName, err)
			}
		}
	}

	return nil
}

// writeCompressedEntry — создаёт zip-запись с указанным уровнем deflate.
func writeCompressedEntry(zw *zip.Writer, name string, level int, licf *LicelFile) error {
	// Сериализуем несжатые данные для вычисления CRC и размеров.
	var rawBuf bytes.Buffer
	if err := licf.WriteTo(&rawBuf, name); err != nil {
		return fmt.Errorf("serializing %q: %w", name, err)
	}
	raw := rawBuf.Bytes()

	// Сжимаем в буфер.
	var compBuf bytes.Buffer
	fw, err := flate.NewWriter(&compBuf, level)
	if err != nil {
		return fmt.Errorf("creating deflate writer for %q: %w", name, err)
	}
	if _, err := fw.Write(raw); err != nil {
		fw.Close()
		return fmt.Errorf("compressing %q: %w", name, err)
	}
	if err := fw.Close(); err != nil {
		return fmt.Errorf("closing deflate writer for %q: %w", name, err)
	}
	compressed := compBuf.Bytes()

	h := crc32.NewIEEE()
	if _, err := h.Write(raw); err != nil {
		return fmt.Errorf("calculating crc32 for %q: %w", name, err)
	}

	fh := &zip.FileHeader{
		Name:               name,
		Method:             zip.Deflate,
		CRC32:              h.Sum32(),
		UncompressedSize64: uint64(len(raw)),
		CompressedSize64:   uint64(len(compressed)),
	}
	fh.SetMode(0644)

	w, err := zw.CreateRaw(fh)
	if err != nil {
		return fmt.Errorf("creating raw zip entry %q: %w", name, err)
	}

	if _, err := w.Write(compressed); err != nil {
		return fmt.Errorf("writing compressed data for %q: %w", name, err)
	}

	return nil
}
