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

// AverageStrategy определяет, как Average получает σ² для весов при
// оптимальном (по обратной дисперсии) усреднении.
type AverageStrategy int

// signalKey — идентификатор сигнального канала в LicelFile.
type signalKey struct {
	DeviceID     string
	Wavelength   float64
	Polarization string
	NCrate       int
}

const (
	// AverageStrategyRecompute (по умолчанию): σ² для весов всегда пересчитывается
	// из модельных предположений — Poisson для BC (σ² = N_i · scale²),
	// глобальная выборочная дисперсия для BT, оптимальная по (BC, BT) для BG.
	// Имеющиеся S2C/S2A/S2G во входных файлах игнорируются при усреднении.
	AverageStrategyRecompute AverageStrategy = iota

	// AverageStrategyPropagate: если у файла есть парный S2C/S2A/S2G,
	// его σ² используется как вес при усреднении. Это точнее, потому что
	// учитывает реальные шумы входов (например, результат предыдущих
	// усреднений). Если σ²-канала нет — fallback к AverageStrategyRecompute.
	AverageStrategyPropagate
)

// AverageOption — функциональная опция для Average.
type AverageOption func(*averageOptions)

type averageOptions struct {
	strategy AverageStrategy
}

// WithStrategy выбирает стратегию получения σ² для весов.
// По умолчанию — AverageStrategyRecompute.
func WithStrategy(s AverageStrategy) AverageOption {
	return func(o *averageOptions) {
		o.strategy = s
	}
}

// Average возвращает один LicelFile, полученный оптимальным (по обратной дисперсии)
// усреднением всех файлов пака, чьи интервалы измерения [start, stop] пересекаются
// с [dt1, dt2].
//
// Каналы усредняются по ключу (DeviceID ∈ {BC, BT, BG}, Wavelength, Polarization, NCrate).
// Для каждого канала BinWidth и NDataPoints должны совпадать во всех усредняемых файлах;
// иначе — ошибка. Метаданные усреднённого файла (сайт, координаты, лазеры, Zenith)
// берутся из первого файла, попавшего в окно; если эти поля различаются между файлами —
// ошибка.
//
// Дисперсия усреднённого сигнала σ²_avg = 1 / Σ(1/σ²_i). На выходе к усреднённому
// сигналу синтезируются S2C/S2A/S2G по правилам v2.8.0 (или, в случае BG, оптимально
// по (BC, BT) как в Glue v2.9.0).
func (lp *LicelPack) Average(dt1, dt2 time.Time, opts ...AverageOption) (LicelFile, error) {
	o := averageOptions{strategy: AverageStrategyRecompute}
	for _, opt := range opts {
		opt(&o)
	}

	if dt2.Before(dt1) {
		return LicelFile{}, fmt.Errorf("average: dt2 (%s) must not be before dt1 (%s)", dt2, dt1)
	}

	// 1. Отбор файлов, чей интервал измерения пересекается с [dt1, dt2].
	var selected []LicelFile
	for _, lf := range lp.Data {
		if lf.MeasurementStopTime.Before(dt1) || lf.MeasurementStartTime.After(dt2) {
			continue
		}
		selected = append(selected, lf)
	}
	if len(selected) == 0 {
		return LicelFile{}, fmt.Errorf("average: no files in time window [%s, %s]", dt1, dt2)
	}

	// 2. Валидация совместимости файлов (метаданные).
	first := selected[0]
	for i, lf := range selected[1:] {
		if lf.MeasurementSite != first.MeasurementSite ||
			lf.AltitudeAboveSeaLevel != first.AltitudeAboveSeaLevel ||
			lf.Longitude != first.Longitude ||
			lf.Latitude != first.Latitude ||
			lf.Zenith != first.Zenith ||
			lf.Laser1NShots != first.Laser1NShots ||
			lf.Laser1Freq != first.Laser1Freq ||
			lf.Laser2NShots != first.Laser2NShots ||
			lf.Laser2Freq != first.Laser2Freq ||
			lf.Laser3NShots != first.Laser3NShots ||
			lf.Laser3Freq != first.Laser3Freq {
			return LicelFile{}, fmt.Errorf("average: file %d incompatible with first (different site/coords/lasers)", i+1)
		}
	}

	// 3. Группировка сигнальных каналов по ключу.
	groups := map[signalKey][]int{}
	for gi := range selected {
		for _, p := range selected[gi].Profiles {
			if p.DeviceID != "BC" && p.DeviceID != "BT" && p.DeviceID != "BG" {
				continue
			}
			k := signalKey{p.DeviceID, p.Wavelength, p.Polarization, p.NCrate}
			groups[k] = append(groups[k], gi)
		}
	}

	// 4-5. Усреднение сигнала для каждой группы.
	avg := LicelFile{
		MeasurementSite:       first.MeasurementSite,
		MeasurementStartTime:  dt1,
		MeasurementStopTime:   dt2,
		AltitudeAboveSeaLevel: first.AltitudeAboveSeaLevel,
		Longitude:             first.Longitude,
		Latitude:              first.Latitude,
		Zenith:                first.Zenith,
		Laser1NShots:          first.Laser1NShots,
		Laser1Freq:            first.Laser1Freq,
		Laser2NShots:          first.Laser2NShots,
		Laser2Freq:            first.Laser2Freq,
		Laser3NShots:          first.Laser3NShots,
		Laser3Freq:            first.Laser3Freq,
		FileLoaded:            true,
		Profiles:              make(LicelProfilesList, 0, len(groups)),
	}

	// Чтобы синтезировать S2C/S2A/S2G на выходе по правилам v2.8.0/v2.9.0,
	// нужно знать усреднённые BC и BT. Соберём их по ходу и слинем в карту.
	avgByKey := map[signalKey]LicelProfile{}

	for key, gis := range groups {
		// Проверяем совместимость канала между файлами группы.
		ref := selected[gis[0]].Profiles
		var refProf *LicelProfile
		for i := range ref {
			p := &ref[i]
			if p.DeviceID == key.DeviceID && p.Wavelength == key.Wavelength &&
				p.Polarization == key.Polarization && p.NCrate == key.NCrate {
				refProf = p
				break
			}
		}
		if refProf == nil {
			continue
		}
		for _, gi := range gis[1:] {
			other, ok := findSignalProfile(&selected[gi], key)
			if !ok {
				return LicelFile{}, fmt.Errorf("average: channel %v disappeared mid-group", key)
			}
			if other.BinWidth != refProf.BinWidth || other.NDataPoints != refProf.NDataPoints || len(other.Data) != len(refProf.Data) {
				return LicelFile{}, fmt.Errorf("average: channel %v has incompatible shape between files (BinWidth/NDataPoints)", key)
			}
		}

		n := len(refProf.Data)
		avgSig := make([]float64, n)
		// Сбор σ²-канала усреднённого сигнала отдельно (для будущего синтеза σ²-каналов на выходе).
		avgVar := make([]float64, n)

		for i := 0; i < n; i++ {
			var numW, denW float64
			for _, gi := range gis {
				sig, _ := findSignalProfile(&selected[gi], key)
				variance := pickVariance(&selected[gi], key, i, o.strategy)
				if variance <= 0 {
					// Вырожденная σ² → игнорируем этот файл в данном бине.
					continue
				}
				w := 1.0 / variance
				numW += w * sig.Data[i]
				denW += w
			}
			if denW == 0 {
				avgSig[i] = 0
				avgVar[i] = 0
				continue
			}
			avgSig[i] = numW / denW
			avgVar[i] = 1.0 / denW
		}

		// Метаданные усреднённого сигнала копируются из референса.
		out := *refProf
		out.Data = avgSig
		out.NDataPoints = n
		avg.Profiles = append(avg.Profiles, out)
		avgByKey[key] = out
	}

	// 6. Синтез S2C/S2A/S2G по правилам v2.8.0/v2.9.0.
	synthVarianceChannels(&avg, avgByKey)

	avg.NDatasets = len(avg.Profiles)
	return avg, nil
}

// findSignalProfile возвращает индекс сигнального профиля по ключу.
func findSignalProfile(lf *LicelFile, key signalKey) (LicelProfile, bool) {
	for i := range lf.Profiles {
		p := &lf.Profiles[i]
		if p.DeviceID == key.DeviceID && p.Wavelength == key.Wavelength &&
			p.Polarization == key.Polarization && p.NCrate == key.NCrate {
			return *p, true
		}
	}
	return LicelProfile{}, false
}

// pickVariance возвращает σ² для бина i сигнального канала key в файле lf
// в соответствии со стратегией стратегии.
func pickVariance(lf *LicelFile, key signalKey, i int, strategy AverageStrategy) float64 {
	var varID string
	switch key.DeviceID {
	case "BC":
		varID = "S2C"
	case "BT":
		varID = "S2A"
	case "BG":
		varID = "S2G"
	default:
		return 0
	}

	if strategy == AverageStrategyPropagate {
		for j := range lf.Profiles {
			p := &lf.Profiles[j]
			if p.DeviceID == varID && p.Wavelength == key.Wavelength &&
				p.Polarization == key.Polarization && p.NCrate == key.NCrate {
				if i < len(p.Data) && p.Data[i] > 0 {
					return p.Data[i]
				}
			}
		}
	}

	// Fallback (или Recompute): σ² по модельным предположениям.
	switch key.DeviceID {
	case "BC":
		return photonVariancePerBinAt(lf, key, i)
	case "BT":
		return analogVarianceGlobalFor(lf, key)
	case "BG":
		return bgVarianceFor(lf, key, i)
	}
	return 0
}

// photonVariancePerBinAt возвращает σ² для бина i фотонного канала key в файле lf:
// N_i · scale², где N_i = max(0, Data[i]/scale).
func photonVariancePerBinAt(lf *LicelFile, key signalKey, i int) float64 {
	for j := range lf.Profiles {
		p := &lf.Profiles[j]
		if p.DeviceID == key.DeviceID && p.Wavelength == key.Wavelength &&
			p.Polarization == key.Polarization && p.NCrate == key.NCrate {
			scale := p.scaleFactor()
			if scale == 0 {
				return 0
			}
			n := p.Data[i] / scale
			if n < 0 {
				n = 0
			}
			return n * scale * scale
		}
	}
	return 0
}

// analogVarianceGlobalFor возвращает σ² аналогового сигнала (последние S2A_WINDOW точек).
func analogVarianceGlobalFor(lf *LicelFile, key signalKey) float64 {
	for j := range lf.Profiles {
		p := &lf.Profiles[j]
		if p.DeviceID == key.DeviceID && p.Wavelength == key.Wavelength &&
			p.Polarization == key.Polarization && p.NCrate == key.NCrate {
			return analogVarianceGlobal(p.Data)
		}
	}
	return 0
}

// bgVarianceFor возвращает σ² для бина i склеенного канала key в файле lf.
// σ²_bg = (σ²_a · σ²_b) / (σ²_a + σ²_b), где σ²_a — глобальная var аналога,
// σ²_b = k² · σ²_photon[i]. k оценивается по всему файлу (нет зон склейки).
func bgVarianceFor(lf *LicelFile, key signalKey, i int) float64 {
	analog, hasAnalog := findSignalProfile(lf, signalKey{DeviceID: "BT", Wavelength: key.Wavelength, Polarization: key.Polarization, NCrate: key.NCrate})
	if !hasAnalog {
		return 0
	}
	photon, hasPhoton := findSignalProfile(lf, signalKey{DeviceID: "BC", Wavelength: key.Wavelength, Polarization: key.Polarization, NCrate: key.NCrate})
	if !hasPhoton {
		return 0
	}
	sigmaA := analogVarianceGlobal(analog.Data)
	if sigmaA == 0 {
		return 0
	}
	scale := photon.scaleFactor()
	if scale == 0 {
		return 0
	}
	var k float64
	var kN int
	for j := range photon.Data {
		if photon.Data[j] == 0 {
			continue
		}
		if j >= len(analog.Data) {
			break
		}
		k += analog.Data[j] / photon.Data[j]
		kN++
	}
	if kN == 0 {
		return 0
	}
	k /= float64(kN)
	n := photon.Data[i] / scale
	if n < 0 {
		n = 0
	}
	sigmaP := n * scale * scale
	sigmaB := k * k * sigmaP
	if sigmaB == 0 {
		return 0
	}
	return (sigmaA * sigmaB) / (sigmaA + sigmaB)
}

// synthVarianceChannels добавляет S2C для BC, S2A для BT и S2G для BG в avg по правилам v2.8.0/v2.9.0.
func synthVarianceChannels(avg *LicelFile, avgByKey map[signalKey]LicelProfile) {
	for k, prof := range avgByKey {
		switch k.DeviceID {
		case "BC":
			scale := prof.scaleFactor()
			data := make([]float64, len(prof.Data))
			for i, v := range prof.Data {
				n := v / scale
				if n < 0 {
					n = 0
				}
				data[i] = n * scale
			}
			s2c := prof
			s2c.Data = data
			s2c.DeviceID = "S2C"
			s2c.Photon = true
			s2c.NDataPoints = len(data)
			avg.Profiles = append(avg.Profiles, s2c)
		case "BT":
			sigma2 := analogVarianceGlobal(prof.Data)
			data := make([]float64, len(prof.Data))
			for i := range data {
				data[i] = sigma2
			}
			s2a := prof
			s2a.Data = data
			s2a.DeviceID = "S2A"
			s2a.Photon = false
			s2a.NDataPoints = len(data)
			avg.Profiles = append(avg.Profiles, s2a)
		case "BG":
			// S2G оптимально по (BC, BT) — повторяем логику Glue.
			bcKey := signalKey{DeviceID: "BC", Wavelength: k.Wavelength, Polarization: k.Polarization, NCrate: k.NCrate}
			btKey := signalKey{DeviceID: "BT", Wavelength: k.Wavelength, Polarization: k.Polarization, NCrate: k.NCrate}
			bc, hasBC := avgByKey[bcKey]
			bt, hasBT := avgByKey[btKey]
			if !hasBC || !hasBT {
				continue
			}
			// k оценивается по всему файлу.
			var kSum float64
			var kN int
			for i := range bc.Data {
				if i >= len(bt.Data) {
					break
				}
				if bc.Data[i] == 0 {
					continue
				}
				kSum += bt.Data[i] / bc.Data[i]
				kN++
			}
			if kN == 0 {
				continue
			}
			k := kSum / float64(kN)
			sigmaA := analogVarianceGlobal(bt.Data)
			photonScale := bc.scaleFactor()
			data := make([]float64, len(prof.Data))
			for i := range prof.Data {
				if i >= len(bc.Data) || i >= len(bt.Data) {
					break
				}
				n := bc.Data[i] / photonScale
				if n < 0 {
					n = 0
				}
				sigmaP := n * photonScale * photonScale
				sigmaB := k * k * sigmaP
				denom := sigmaA + sigmaB
				if denom <= 0 {
					data[i] = 0
					continue
				}
				data[i] = (sigmaA * sigmaB) / denom
			}
			s2g := prof
			s2g.Data = data
			s2g.DeviceID = "S2G"
			s2g.Photon = false
			s2g.NDataPoints = len(data)
			avg.Profiles = append(avg.Profiles, s2g)
		}
	}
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
