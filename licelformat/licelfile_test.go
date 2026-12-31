package licelformat

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// filterProfiles возвращает подмножество профилей, удовлетворяющих условию.
// Локальный helper тестов: на LicelProfilesList нет метода фильтрации,
// поэтому делаем простой линейный проход.
func filterProfiles(list LicelProfilesList, cond func(*LicelProfile) bool) []*LicelProfile {
	var out []*LicelProfile
	for i := range list {
		if cond(&list[i]) {
			out = append(out, &list[i])
		}
	}
	return out
}

// --- str2Bool / str2Int / str2Float ---

func TestStr2Bool(t *testing.T) {
	tests := []struct {
		input  string
		expect bool
		err    bool
	}{
		{"1", true, false},
		{"0", false, false},
		{"t", true, false},
		{"f", false, false},
		{"true", true, false},
		{"false", false, false},
		{"", false, true},
		{"invalid", false, true},
	}
	for _, tt := range tests {
		v, err := str2Bool(tt.input)
		if tt.err {
			assert.Error(t, err, "input: %q", tt.input)
		} else {
			require.NoError(t, err, "input: %q", tt.input)
			assert.Equal(t, tt.expect, v, "input: %q", tt.input)
		}
	}
}

func TestStr2Int(t *testing.T) {
	v, err := str2Int("42")
	require.NoError(t, err)
	assert.Equal(t, 42, v)

	_, err = str2Int("abc")
	assert.Error(t, err)
}

func TestStr2Float(t *testing.T) {
	v, err := str2Float("3.14")
	require.NoError(t, err)
	assert.Equal(t, 3.14, v)

	_, err = str2Float("abc")
	assert.Error(t, err)
}

// --- bytesToFloat64Array ---

func TestBytesToFloat64Array(t *testing.T) {
	// raw bytes: int32 1, 2, 3 (little-endian)
	raw := []byte{1, 0, 0, 0, 2, 0, 0, 0, 3, 0, 0, 0}
	result := bytesToFloat64Array(raw)
	assert.Equal(t, []float64{1, 2, 3}, result)
}

// --- scaleFactor ---

func TestScaleFactor_Photon(t *testing.T) {
	pr := LicelProfile{Photon: true, NShots: 2000}
	scale := pr.scaleFactor()
	assert.InDelta(t, 1.0/(2000.0*0.05), scale, 1e-10)
}

func TestScaleFactor_Analog(t *testing.T) {
	pr := LicelProfile{Photon: false, AdcBits: 12, NShots: 2001, DiscrLevel: 0.5}
	adcScale := 1 << pr.AdcBits
	expected := 0.5 * 1000.0 / float64(adcScale*2001)
	assert.InDelta(t, expected, pr.scaleFactor(), 1e-10)
}

// --- parseTime ---

func TestParseTime(t *testing.T) {
	ts, err := parseTime("10/02/2020 19:22:35")
	require.NoError(t, err)
	assert.Equal(t, 2020, ts.Year())
	assert.Equal(t, time.February, ts.Month())
	assert.Equal(t, 10, ts.Day())
	assert.Equal(t, 19, ts.Hour())
	assert.Equal(t, 22, ts.Minute())
	assert.Equal(t, 35, ts.Second())
	assert.Equal(t, time.Local, ts.Location())
}

func TestParseTime_Invalid(t *testing.T) {
	_, err := parseTime("not a date")
	assert.Error(t, err)
}

func TestParseTime_WrongOrder(t *testing.T) {
	// MM/DD/YYYY instead of DD/MM/YYYY
	_, err := parseTime("30/02/2020 19:22:35")
	assert.Error(t, err)
}

// --- Save → round-trip test ---

func TestLicelFile_Save_Roundtrip(t *testing.T) {
	// Load a real LICEL file
	testFile := filepath.Join("..", "testdata", "b2021019.223500")

	lf, err := LoadLicelFile(testFile)
	require.NoError(t, err, "loading test file")

	// Save to temporary directory
	tmpDir := t.TempDir()
	savedPath := filepath.Join(tmpDir, "roundtrip.dat")

	err = lf.Save(savedPath)
	require.NoError(t, err, "saving file")

	// Read back
	lf2, err := LoadLicelFile(savedPath)
	require.NoError(t, err, "reloading saved file")

	assert.Equal(t, lf.MeasurementSite, lf2.MeasurementSite)
	assert.Equal(t, lf.MeasurementStartTime, lf2.MeasurementStartTime)
	assert.Equal(t, lf.MeasurementStopTime, lf2.MeasurementStopTime)
	assert.Equal(t, lf.AltitudeAboveSeaLevel, lf2.AltitudeAboveSeaLevel)
	assert.Equal(t, lf.Longitude, lf2.Longitude)
	assert.Equal(t, lf.Latitude, lf2.Latitude)
	assert.Equal(t, lf.Zenith, lf2.Zenith)
	assert.Equal(t, lf.Laser1NShots, lf2.Laser1NShots)
	assert.Equal(t, lf.Laser1Freq, lf2.Laser1Freq)
	assert.Equal(t, lf.Laser2NShots, lf2.Laser2NShots)
	assert.Equal(t, lf.Laser2Freq, lf2.Laser2Freq)
	assert.Equal(t, lf.NDatasets, lf2.NDatasets)
	assert.Equal(t, lf.Laser3NShots, lf2.Laser3NShots)
	assert.Equal(t, lf.Laser3Freq, lf2.Laser3Freq)

	require.Len(t, lf2.Profiles, len(lf.Profiles))
	for i := range lf.Profiles {
		assert.Equal(t, lf.Profiles[i].Active, lf2.Profiles[i].Active, "profile %d Active", i)
		assert.Equal(t, lf.Profiles[i].Photon, lf2.Profiles[i].Photon, "profile %d Photon", i)
		assert.Equal(t, lf.Profiles[i].LaserType, lf2.Profiles[i].LaserType, "profile %d LaserType", i)
		assert.Equal(t, lf.Profiles[i].NDataPoints, lf2.Profiles[i].NDataPoints, "profile %d NDataPoints", i)
		assert.Equal(t, lf.Profiles[i].Reserved, lf2.Profiles[i].Reserved, "profile %d Reserved", i)
		assert.Equal(t, lf.Profiles[i].HighVoltage, lf2.Profiles[i].HighVoltage, "profile %d HighVoltage", i)
		assert.Equal(t, lf.Profiles[i].BinWidth, lf2.Profiles[i].BinWidth, "profile %d BinWidth", i)
		assert.Equal(t, lf.Profiles[i].Wavelength, lf2.Profiles[i].Wavelength, "profile %d Wavelength", i)
		assert.Equal(t, lf.Profiles[i].Polarization, lf2.Profiles[i].Polarization, "profile %d Polarization", i)
		assert.Equal(t, lf.Profiles[i].BinShift, lf2.Profiles[i].BinShift, "profile %d BinShift", i)
		assert.Equal(t, lf.Profiles[i].DecBinShift, lf2.Profiles[i].DecBinShift, "profile %d DecBinShift", i)
		assert.Equal(t, lf.Profiles[i].AdcBits, lf2.Profiles[i].AdcBits, "profile %d AdcBits", i)
		assert.Equal(t, lf.Profiles[i].NShots, lf2.Profiles[i].NShots, "profile %d NShots", i)
		assert.InDelta(t, lf.Profiles[i].DiscrLevel, lf2.Profiles[i].DiscrLevel, 1e-6, "profile %d DiscrLevel", i)
		assert.Equal(t, lf.Profiles[i].DeviceID, lf2.Profiles[i].DeviceID, "profile %d DeviceID", i)
		assert.Equal(t, lf.Profiles[i].NCrate, lf2.Profiles[i].NCrate, "profile %d NCrate", i)

		require.Len(t, lf2.Profiles[i].Data, len(lf.Profiles[i].Data), "profile %d Data length", i)
		for j := range lf.Profiles[i].Data {
			assert.InDelta(t, lf.Profiles[i].Data[j], lf2.Profiles[i].Data[j], 0.1, "profile %d data[%d]", i, j)
		}
	}
}

// --- SetMaxDist ---

func TestLicelFile_SetMaxDist(t *testing.T) {
	lf := LicelFile{
		Profiles: LicelProfilesList{
			{BinWidth: 7.5, NDataPoints: 100, Data: make([]float64, 100)},
			{BinWidth: 7.5, NDataPoints: 200, Data: make([]float64, 200)},
		},
	}

	err := lf.SetMaxDist(375) // idx = 50 for both
	require.NoError(t, err)
	assert.Equal(t, 50, lf.Profiles[0].NDataPoints)
	assert.Len(t, lf.Profiles[0].Data, 50)
	assert.Equal(t, 50, lf.Profiles[1].NDataPoints)
	assert.Len(t, lf.Profiles[1].Data, 50)
}

func TestLicelFile_SetMaxDist_Error(t *testing.T) {
	lf := LicelFile{
		Profiles: LicelProfilesList{
			{BinWidth: 7.5, NDataPoints: 100, Data: make([]float64, 100)},
			{BinWidth: 7.5, NDataPoints: 10, Data: make([]float64, 10)}, // will fail
		},
	}

	err := lf.SetMaxDist(375) // idx = 50 > 10 for profile 1
	assert.Error(t, err)
}

// --- SelectProfile ---

func TestLicelFile_SelectProfile(t *testing.T) {
	lf := LicelFile{
		Profiles: LicelProfilesList{
			{DeviceID: "BT", Photon: false, Wavelength: 355, Polarization: "o"},
			{DeviceID: "BC", Photon: true, Wavelength: 532, Polarization: "p"},
			{DeviceID: "BC", Photon: true, Wavelength: 1064, Polarization: "s"},
		},
	}

	pr, ok := lf.SelectProfile(true, 532, "")
	assert.True(t, ok)
	assert.Equal(t, 532.0, pr.Wavelength)

	pr, ok = lf.SelectProfile(true, 532, "p")
	assert.True(t, ok)
	assert.Equal(t, 532.0, pr.Wavelength)

	pr, ok = lf.SelectProfile(true, 532, "o")
	assert.False(t, ok)

	pr, ok = lf.SelectProfile(true, 999, "")
	assert.False(t, ok)
	assert.Equal(t, LicelProfile{}, pr)
}

// --- LoadLicelFile ---

func TestLoadLicelFile_NonExistent(t *testing.T) {
	_, err := LoadLicelFile("/nonexistent/file.licel")
	assert.Error(t, err)
}

func TestLoadLicelFile_Testdata(t *testing.T) {
	testFile := filepath.Join("..", "testdata", "b2021019.223500")
	lf, err := LoadLicelFile(testFile)
	require.NoError(t, err)

	assert.True(t, lf.FileLoaded)
	assert.Equal(t, "Vladivos", lf.MeasurementSite)
	assert.Equal(t, 20.0, lf.AltitudeAboveSeaLevel)
	assert.InDelta(t, 131.9, lf.Longitude, 0.1)
	assert.InDelta(t, 43.1, lf.Latitude, 0.1)
	assert.Equal(t, 50.0, lf.Zenith)
	assert.Equal(t, 2001, lf.Laser1NShots)
	assert.Equal(t, 20, lf.Laser1Freq)
	// 6 BC + 6 BT в файле; фича addErrorEstimateProfiles дописывает S2C/S2A для каждого
	// исходного канала, поэтому в памяти 12 + 12 = 24 профиля.
	assert.Equal(t, 24, lf.NDatasets)
	assert.Len(t, lf.Profiles, 24)
	assert.Equal(t, 16380, lf.Profiles[0].NDataPoints)
}

// --- Save errors ---

func TestLicelFile_Save_InvalidPath(t *testing.T) {
	lf := LicelFile{Profiles: LicelProfilesList{{}}}
	err := lf.Save("/nonexistent/dir/file.dat")
	assert.Error(t, err)
}

// --- Format*Lines ---

func TestFormatFirstLine(t *testing.T) {
	lf := LicelFile{}
	s := lf.formatFirstLine("myfile.dat")
	assert.Contains(t, s, "myfile.dat")
	assert.Contains(t, s, "\r\n")
}

func TestFormatSecondLine(t *testing.T) {
	lf := LicelFile{
		MeasurementSite:       "Test",
		MeasurementStartTime:  time.Date(2020, 2, 10, 19, 22, 35, 0, time.UTC),
		MeasurementStopTime:   time.Date(2020, 2, 10, 19, 24, 15, 0, time.UTC),
		AltitudeAboveSeaLevel: 20,
		Longitude:             131.9,
		Latitude:              43.1,
		Zenith:                50,
	}
	s := lf.formatSecondLine()
	assert.Contains(t, s, "Test")
	assert.Contains(t, s, "0131.9")
	assert.Contains(t, s, "0043.1")
	assert.Contains(t, s, "50")
}

func TestFormatThirdLine(t *testing.T) {
	lf := LicelFile{
		Laser1NShots: 2001,
		Laser1Freq:   20,
		Laser2NShots: 0,
		Laser2Freq:   10,
		NDatasets:    12,
		Laser3NShots: 0,
		Laser3Freq:   10,
	}
	s := lf.formatThirdLine()
	assert.Contains(t, s, "0002001")
	assert.Contains(t, s, "0020")
	assert.Contains(t, s, "12")
}

// --- Glue ---

func TestLicelFile_Glue_Success(t *testing.T) {
	n := 100
	analogData := make([]float64, n)
	photonData := make([]float64, n)
	for i := 0; i < n; i++ {
		analogData[i] = float64(1000 + i*10)
		photonData[i] = float64(200 + i)
	}

	lf := LicelFile{
		Profiles: LicelProfilesList{
			{DeviceID: "BT", Photon: false, Wavelength: 532, Polarization: "p", BinWidth: 7.5, NDataPoints: n, Data: analogData, Active: true, LaserType: 1, NShots: 2001, DiscrLevel: 0.5},
			{DeviceID: "BC", Photon: true, Wavelength: 532, Polarization: "p", BinWidth: 7.5, NDataPoints: n, Data: photonData, Active: true, LaserType: 1, NShots: 2000, DiscrLevel: 0.005},
		},
	}

	pair, err := lf.Glue(532, 150, 300, "p")
	require.NoError(t, err)
	bg, s2g := pair[0], pair[1]

	assert.Equal(t, "BG", bg.DeviceID)
	assert.False(t, bg.Photon)
	assert.Equal(t, 532.0, bg.Wavelength)
	assert.Equal(t, "p", bg.Polarization)
	assert.Equal(t, n, len(bg.Data))

	assert.Equal(t, "S2G", s2g.DeviceID)
	assert.False(t, s2g.Photon)
	assert.Equal(t, bg.Wavelength, s2g.Wavelength)
	assert.Equal(t, bg.Polarization, s2g.Polarization)
	assert.Equal(t, bg.NCrate, s2g.NCrate)
	assert.Equal(t, n, len(s2g.Data))

	// k вычисляется на [idx1, idx2] = [20, 40]
	var sumK float64
	cnt := 0
	for i := 20; i <= 40; i++ {
		if photonData[i] != 0 {
			sumK += analogData[i] / photonData[i]
			cnt++
		}
	}
	k := sumK / float64(cnt)

	// Оценки дисперсий, которые использует Glue.
	sigma2Analog := testAnalogVariance(analogData)
	photonScale := scaleForPhotonTest(2000.0, 0.005)

	// h < h1 (i < 20): bg = analog, s2g = σ²_a (константа).
	for i := 0; i < 20; i++ {
		assert.Equal(t, analogData[i], bg.Data[i], "at index %d (h < h1)", i)
		assert.InDelta(t, sigma2Analog, s2g.Data[i], 1e-9, "s2g at index %d (h < h1)", i)
	}

	// h1 ≤ h ≤ h2: оптимальная склейка (Cunningham) и её дисперсия.
	for i := 20; i <= 40; i++ {
		a := analogData[i]
		b := k * photonData[i]
		varP := photonData[i] / photonScale
		if varP < 0 {
			varP = 0
		}
		varP2 := varP * photonScale * photonScale // σ²_photon в шкале Data (как в реализации)
		varB := k * k * varP2
		denom := sigma2Analog + varB
		expectedBG := (varB*a + sigma2Analog*b) / denom
		expectedS2G := (sigma2Analog * varB) / denom
		assert.InDelta(t, expectedBG, bg.Data[i], 1e-9, "bg at index %d (glue zone)", i)
		assert.InDelta(t, expectedS2G, s2g.Data[i], 1e-9, "s2g at index %d (glue zone)", i)
	}

	// h > h2 (i > 40): bg = k·photon, s2g = k²·σ²_photon[i] (в шкале Data).
	for i := 41; i < n; i++ {
		expectedBG := k * photonData[i]
		varP := photonData[i] / photonScale
		if varP < 0 {
			varP = 0
		}
		expectedS2G := k * k * varP * photonScale * photonScale
		assert.InDelta(t, expectedBG, bg.Data[i], 1e-9, "at index %d (h > h2)", i)
		assert.InDelta(t, expectedS2G, s2g.Data[i], 1e-9, "s2g at index %d (h > h2)", i)
	}
}

// testAnalogVariance повторяет логику analogVarianceGlobal, чтобы тест мог
// предсказать ожидаемое значение σ²_a без зависимости от приватных деталей реализации.
func testAnalogVariance(data []float64) float64 {
	n := len(data)
	m := 400
	if m > n {
		m = n
	}
	if m == 0 {
		return 0
	}
	tail := data[n-m : n]
	var mean float64
	for _, v := range tail {
		mean += v
	}
	mean /= float64(m)
	var varSum float64
	for _, v := range tail {
		d := v - mean
		varSum += d * d
	}
	sigma2 := varSum / float64(m)
	return sigma2 * (1 + 1.0/float64(m))
}

// scaleForPhotonTest возвращает масштаб фотонного канала для теста:
// 1 / (NShots * 0.05).
func scaleForPhotonTest(nShots, _ float64) float64 {
	return 1.0 / (nShots * 0.05)
}

func TestLicelFile_Glue_MissingAnalog(t *testing.T) {
	lf := LicelFile{
		Profiles: LicelProfilesList{
			{DeviceID: "BC", Photon: true, Wavelength: 532, Polarization: "p", BinWidth: 7.5, Data: make([]float64, 100)},
		},
	}
	_, err := lf.Glue(532, 10, 50, "p")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "analog channel not found")
}

func TestLicelFile_Glue_MissingPhoton(t *testing.T) {
	lf := LicelFile{
		Profiles: LicelProfilesList{
			{DeviceID: "BT", Photon: false, Wavelength: 532, Polarization: "p", BinWidth: 7.5, Data: make([]float64, 100)},
		},
	}
	_, err := lf.Glue(532, 10, 50, "p")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "photon channel not found")
}

func TestLicelFile_Glue_InvalidRange(t *testing.T) {
	lf := LicelFile{
		Profiles: LicelProfilesList{
			{DeviceID: "BT", Photon: false, Wavelength: 532, Polarization: "p", BinWidth: 7.5, Data: make([]float64, 100)},
			{DeviceID: "BC", Photon: true, Wavelength: 532, Polarization: "p", BinWidth: 7.5, Data: make([]float64, 100)},
		},
	}
	_, err := lf.Glue(532, 50, 10, "p")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "h1")
	assert.Contains(t, err.Error(), "must be less than h2")
}

func TestLicelFile_Glue_H1OutOfRange(t *testing.T) {
	lf := LicelFile{
		Profiles: LicelProfilesList{
			{DeviceID: "BT", Photon: false, Wavelength: 532, Polarization: "p", BinWidth: 7.5, Data: make([]float64, 10)},
			{DeviceID: "BC", Photon: true, Wavelength: 532, Polarization: "p", BinWidth: 7.5, Data: make([]float64, 10)},
		},
	}
	_, err := lf.Glue(532, 200, 300, "p") // h1 maps to idx 26, exceeds dataLen 10
	assert.Error(t, err)
}

func TestLicelFile_Glue_AllZeroPhoton(t *testing.T) {
	lf := LicelFile{
		Profiles: LicelProfilesList{
			{DeviceID: "BT", Photon: false, Wavelength: 532, Polarization: "p", BinWidth: 7.5, Data: []float64{100, 200, 300, 400}},
			{DeviceID: "BC", Photon: true, Wavelength: 532, Polarization: "p", BinWidth: 7.5, Data: []float64{0, 0, 0, 0}},
		},
	}
	_, err := lf.Glue(532, 0, 22, "p") // idx2=2, dataLen=4 — попадает в диапазон, но photon=0
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "all photon data values are zero")
}

func TestLicelFile_Glue_DataLengthMismatch(t *testing.T) {
	// photon shorter than analog — uses min length
	lf := LicelFile{
		Profiles: LicelProfilesList{
			{DeviceID: "BT", Photon: false, Wavelength: 532, Polarization: "p", BinWidth: 7.5, Data: []float64{100, 200, 300, 400, 500, 600}},
			{DeviceID: "BC", Photon: true, Wavelength: 532, Polarization: "p", BinWidth: 7.5, Data: []float64{10, 20, 30}},
		},
	}
	pair, err := lf.Glue(532, 0, 15, "p") // idx2=2, fits in 3
	require.NoError(t, err)
	assert.Equal(t, 3, len(pair[0].Data))
	assert.Equal(t, 3, len(pair[1].Data))
}

func TestLicelFile_Glue_ReturnsS2G(t *testing.T) {
	// Проверяет форму возвращаемой пары.
	analogData := make([]float64, 100)
	photonData := make([]float64, 100)
	for i := range analogData {
		analogData[i] = float64(1000 + i*10)
		photonData[i] = float64(200 + i)
	}
	lf := LicelFile{
		Profiles: LicelProfilesList{
			{DeviceID: "BT", Photon: false, Wavelength: 532, Polarization: "p", BinWidth: 7.5, Data: analogData, NShots: 2001, DiscrLevel: 0.5},
			{DeviceID: "BC", Photon: true, Wavelength: 532, Polarization: "p", BinWidth: 7.5, Data: photonData, NShots: 2000, DiscrLevel: 0.005},
		},
	}
	pair, err := lf.Glue(532, 150, 300, "p")
	require.NoError(t, err)
	require.Len(t, pair, 2)
	assert.Equal(t, "BG", pair[0].DeviceID)
	assert.Equal(t, "S2G", pair[1].DeviceID)
	assert.False(t, pair[1].Photon)
	assert.Equal(t, pair[0].Wavelength, pair[1].Wavelength)
	assert.Equal(t, pair[0].Polarization, pair[1].Polarization)
	assert.Equal(t, pair[0].NCrate, pair[1].NCrate)
	assert.Equal(t, pair[0].BinWidth, pair[1].BinWidth)
	assert.Equal(t, len(pair[0].Data), len(pair[1].Data))
}

func TestLicelFile_Glue_S2G_ZeroVarianceGuards(t *testing.T) {
	// В зоне склейки оба канала нулевые → σ²_a = 0, σ²_photon = 0 → защита от 0/0.
	// Чтобы k корректно посчитался, в одном бине зоны [idx1, idx2] должен быть
	// ненулевой фотон, иначе Glue вернёт ошибку "all photon data values are zero".
	data := make([]float64, 100)
	for i := range data {
		data[i] = 0
	}
	// Чтобы k посчитался: в бине idx1 = 0 положим analog=10, photon=10 → k=1.
	data[0] = 10
	lf := LicelFile{
		Profiles: LicelProfilesList{
			{DeviceID: "BT", Photon: false, Wavelength: 532, Polarization: "p", BinWidth: 7.5, Data: data, NShots: 2001, DiscrLevel: 0.5},
			{DeviceID: "BC", Photon: true, Wavelength: 532, Polarization: "p", BinWidth: 7.5, Data: data, NShots: 2000, DiscrLevel: 0.005},
		},
	}
	pair, err := lf.Glue(532, 0, 300, "p")
	require.NoError(t, err)
	// σ²_a = 0 (все нули в хвосте тоже нули), σ²_photon[i] = 0 → denom=0 → защита.
	for i := 1; i <= 40; i++ {
		assert.Equal(t, 0.0, pair[0].Data[i], "bg[%d]", i)
		assert.Equal(t, 0.0, pair[1].Data[i], "s2g[%d]", i)
	}
}

// --- LoadLicelFileFromReader ---

func TestLoadLicelFileFromReader_Empty(t *testing.T) {
	_, err := LoadLicelFileFromReader(os.Stdin)
	// Will fail because os.Stdin has no data
	assert.Error(t, err)
}

// --- error-estimate profiles (S2C, S2A) ---

func TestLoadLicelFile_AddsS2CForPhotonChannel(t *testing.T) {
	lf := loadFileForErrorEstimateTest(t, LicelProfilesList{
		{
			DeviceID:     "BC",
			Photon:       true,
			Active:       true,
			LaserType:    1,
			NDataPoints:  4,
			Wavelength:   355,
			Polarization: "o",
			BinWidth:     7.5,
			NShots:       2000,
			DiscrLevel:   3.1746,
			NCrate:       0,
			Data:         []float64{100, 200, 300, 400},
		},
		{
			DeviceID:     "BC",
			Photon:       true,
			Active:       true,
			LaserType:    1,
			NDataPoints:  4,
			Wavelength:   532,
			Polarization: "p",
			BinWidth:     7.5,
			NShots:       2000,
			DiscrLevel:   3.1746,
			NCrate:       1,
			Data:         []float64{10, 20, 30, 40},
		},
	})

	// Каждому BC должен соответствовать парный S2C.
	var s2c []*LicelProfile
	for i := range lf.Profiles {
		if lf.Profiles[i].IsS2C() {
			s2c = append(s2c, &lf.Profiles[i])
		}
	}
	require.Len(t, s2c, 2, "each BC must get a matching S2C")

	for _, p := range s2c {
		assert.Equal(t, "S2C", p.DeviceID)
		assert.True(t, p.Photon)
		assert.Equal(t, p.NDataPoints, len(p.Data))
		// Проверяем соответствие BC: у каждого BC с тем же ключом должен быть S2C.
		match, ok := lf.SelectProfile(true, p.Wavelength, p.Polarization)
		require.True(t, ok, "matching BC must be present for synthesized S2C")
		assert.Equal(t, match.Wavelength, p.Wavelength)
		assert.Equal(t, match.NCrate, p.NCrate)
	}
}

func TestLoadLicelFile_AddsS2AForAnalogChannel(t *testing.T) {
	// Длинный BT-канал с известной дисперсией: 1000 точек, среднее 50,
	// отклонения ±5, значит σ²_sample ≈ 25.
	btData := make([]float64, 1000)
	for i := range btData {
		if i%2 == 0 {
			btData[i] = 55
		} else {
			btData[i] = 45
		}
	}

	lf := loadFileForErrorEstimateTest(t, LicelProfilesList{
		{
			DeviceID:     "BT",
			Photon:       false,
			Active:       true,
			LaserType:    1,
			NDataPoints:  len(btData),
			Wavelength:   355,
			Polarization: "o",
			BinWidth:     7.5,
			NShots:       2001,
			DiscrLevel:   0.5,
			AdcBits:      12,
			NCrate:       0,
			Data:         btData,
		},
	})

	s2a := filterProfiles(lf.Profiles, func(p *LicelProfile) bool { return p.IsS2A() })
	require.Len(t, s2a, 1)
	assert.Equal(t, "S2A", s2a[0].DeviceID)
	assert.False(t, s2a[0].Photon)

	// S2A.Data[i] — константа σ²_sample * (1 + 1/M_eff) для всех бинов.
	// M_eff = min(400, 1000) = 400, σ²_sample = 25 (выборочная дисперсия чередующихся 45/55).
	// Допуск широкий: BT-канал проходит Save→Load через int32, и масштаб ~6e-5
	// даёт относительную ошибку ~1e-7 на бин, что после усреднения и возведения
	// в дисперсию накапливается в ~1e-4 по σ².
	expected := 25.0 * (1 + 1.0/400.0)
	for i, v := range s2a[0].Data {
		assert.InDelta(t, expected, v, 1e-3, "bin %d", i)
	}
}

func TestLoadLicelFile_LeavesExistingVariancesAlone(t *testing.T) {
	// Содержит BC + готовый S2C + BT + готовый S2A — добавлено быть не должно.
	src := LicelProfilesList{
		{
			DeviceID:     "BC",
			Photon:       true,
			Active:       true,
			LaserType:    1,
			NDataPoints:  3,
			Wavelength:   355,
			Polarization: "o",
			BinWidth:     7.5,
			NShots:       2000,
			DiscrLevel:   3.1746,
			NCrate:       0,
			Data:         []float64{100, 200, 300},
		},
		{
			DeviceID:     "S2C",
			Photon:       true,
			Active:       true,
			LaserType:    1,
			NDataPoints:  3,
			Wavelength:   355,
			Polarization: "o",
			BinWidth:     7.5,
			NShots:       2000,
			DiscrLevel:   3.1746,
			NCrate:       0,
			Data:         []float64{-999, -999, -999}, // sentinel — если заменится, тест увидит
		},
		{
			DeviceID:     "BT",
			Photon:       false,
			Active:       true,
			LaserType:    1,
			NDataPoints:  500,
			Wavelength:   532,
			Polarization: "p",
			BinWidth:     7.5,
			NShots:       2001,
			DiscrLevel:   0.5,
			AdcBits:      12,
			NCrate:       1,
			Data:         make([]float64, 500),
		},
		{
			DeviceID:     "S2A",
			Photon:       false,
			Active:       true,
			LaserType:    1,
			NDataPoints:  500,
			Wavelength:   532,
			Polarization: "p",
			BinWidth:     7.5,
			NShots:       2001,
			DiscrLevel:   0.5,
			AdcBits:      12,
			NCrate:       1,
			Data:         make([]float64, 500), // sentinel: всё 0
		},
	}

	lf := loadFileForErrorEstimateTest(t, src)

	s2c := filterProfiles(lf.Profiles, func(p *LicelProfile) bool { return p.IsS2C() })
	require.Len(t, s2c, 1, "existing S2C must not be duplicated")
	assert.Equal(t, []float64{-999, -999, -999}, s2c[0].Data, "existing S2C.Data must not be overwritten")

	s2a := filterProfiles(lf.Profiles, func(p *LicelProfile) bool { return p.IsS2A() })
	require.Len(t, s2a, 1, "existing S2A must not be duplicated")
	for _, v := range s2a[0].Data {
		assert.Equal(t, 0.0, v, "existing S2A.Data must not be overwritten")
	}
}

func TestLoadLicelFile_NoPhotonOrAnalog_NoVarianceChannels(t *testing.T) {
	// Только BG-канал — S2C/S2A не должны появляться.
	lf := loadFileForErrorEstimateTest(t, LicelProfilesList{
		{
			DeviceID:     "BG",
			Photon:       false,
			Active:       true,
			LaserType:    1,
			NDataPoints:  3,
			Wavelength:   355,
			Polarization: "o",
			BinWidth:     7.5,
			NShots:       2001,
			DiscrLevel:   0.5,
			NCrate:       0,
			Data:         []float64{1000, 2000, 3000},
		},
	})

	for _, p := range lf.Profiles {
		assert.False(t, p.IsS2C(), "no S2C expected for BG-only file")
		assert.False(t, p.IsS2A(), "no S2A expected for BG-only file")
	}
}

func TestLoadLicelFile_S2CValuesMatchCounts(t *testing.T) {
	// BC.Data[i] = N_i * scale(BC). После загрузки (но до addErrorEstimateProfiles)
	// значения те же. S2C.Data[i] должно быть N_i * scale = BC.Data[i] (для N_i ≥ 0).
	srcData := []float64{100, 200, 300, 400}

	lf := loadFileForErrorEstimateTest(t, LicelProfilesList{
		{
			DeviceID:     "BC",
			Photon:       true,
			Active:       true,
			LaserType:    1,
			NDataPoints:  len(srcData),
			Wavelength:   355,
			Polarization: "o",
			BinWidth:     7.5,
			NShots:       2000,
			DiscrLevel:   3.1746,
			NCrate:       0,
			Data:         srcData,
		},
	})

	s2c := filterProfiles(lf.Profiles, func(p *LicelProfile) bool { return p.IsS2C() })
	require.Len(t, s2c, 1)
	for i, v := range s2c[0].Data {
		assert.InDelta(t, srcData[i], v, 1e-9, "bin %d: σ² = N_i * scale, BC.Data[i] already in scaled units", i)
	}
}

func TestLoadLicelFile_S2AValuesMatchVariance(t *testing.T) {
	// BT-канал длиной 600: первые 200 точек — мусор (для проверки, что окно берётся
	// с конца), последние 400 — строгое чередование 10/20, σ²_sample = 25.
	btData := make([]float64, 600)
	for i := 0; i < 200; i++ {
		btData[i] = -1e9 // intentionally out-of-band to ensure window ignores it
	}
	for i := 200; i < 600; i++ {
		if (i-200)%2 == 0 {
			btData[i] = 10
		} else {
			btData[i] = 20
		}
	}

	lf := loadFileForErrorEstimateTest(t, LicelProfilesList{
		{
			DeviceID:     "BT",
			Photon:       false,
			Active:       true,
			LaserType:    1,
			NDataPoints:  len(btData),
			Wavelength:   355,
			Polarization: "o",
			BinWidth:     7.5,
			NShots:       2001,
			DiscrLevel:   0.5,
			AdcBits:      12,
			NCrate:       0,
			Data:         btData,
		},
	})

	s2a := filterProfiles(lf.Profiles, func(p *LicelProfile) bool { return p.IsS2A() })
	require.Len(t, s2a, 1)

	// M_eff = min(400, 600) = 400; σ²_sample по последним 400 точкам (ровно 10/20) = 25.
	// Допуск широкий: см. TestLoadLicelFile_AddsS2AForAnalogChannel — BT-канал
	// проходит через int32 и теряет точность при типичном масштабе.
	expected := 25.0 * (1 + 1.0/400.0)
	for i, v := range s2a[0].Data {
		assert.InDelta(t, expected, v, 1e-3, "bin %d", i)
	}
}

func TestLicelFile_Save_RoundtripWithErrorEstimates(t *testing.T) {
	// Save → Load: S2C / S2A должны остаться, не дублироваться.
	now := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	src := LicelFile{
		MeasurementSite:       "Test",
		MeasurementStartTime:  now,
		MeasurementStopTime:   now.Add(time.Minute),
		AltitudeAboveSeaLevel: 10,
		Longitude:             0,
		Latitude:              0,
		Zenith:                0,
		Laser1NShots:          100,
		Laser1Freq:            10,
		NDatasets:             4, // BC + S2C + BT + S2A
		Profiles: LicelProfilesList{
			{
				DeviceID:     "BC",
				Photon:       true,
				Active:       true,
				LaserType:    1,
				NDataPoints:  3,
				Wavelength:   355,
				Polarization: "o",
				BinWidth:     7.5,
				NShots:       2000,
				DiscrLevel:   3.1746,
				NCrate:       0,
				Data:         []float64{100, 200, 300},
			},
			{
				DeviceID:     "S2C",
				Photon:       true,
				Active:       true,
				LaserType:    1,
				NDataPoints:  3,
				Wavelength:   355,
				Polarization: "o",
				BinWidth:     7.5,
				NShots:       2000,
				DiscrLevel:   3.1746,
				NCrate:       0,
				Data:         []float64{100, 200, 300},
			},
			{
				DeviceID:     "BT",
				Photon:       false,
				Active:       true,
				LaserType:    1,
				NDataPoints:  500,
				Wavelength:   532,
				Polarization: "p",
				BinWidth:     7.5,
				NShots:       2001,
				DiscrLevel:   0.5,
				AdcBits:      12,
				NCrate:       1,
				Data:         make([]float64, 500),
			},
			{
				DeviceID:     "S2A",
				Photon:       false,
				Active:       true,
				LaserType:    1,
				NDataPoints:  500,
				Wavelength:   532,
				Polarization: "p",
				BinWidth:     7.5,
				NShots:       2001,
				DiscrLevel:   0.5,
				AdcBits:      12,
				NCrate:       1,
				Data:         make([]float64, 500),
			},
		},
	}

	tmpDir := t.TempDir()
	fname := filepath.Join(tmpDir, "with_variance.dat")
	require.NoError(t, src.Save(fname))

	loaded, err := LoadLicelFile(fname)
	require.NoError(t, err)

	// И BC, и BT уже имели пары S2C/S2A — после повторной загрузки не должны дублироваться,
	// а сами S2C/S2A — должны сохраниться (round-trip).
	assert.Equal(t, len(src.Profiles), len(loaded.Profiles),
		"S2C/S2A must not be duplicated on round-trip; profiles count: %d vs %d",
		len(src.Profiles), len(loaded.Profiles))

	sawS2C, sawS2A := false, false
	for _, p := range loaded.Profiles {
		if p.DeviceID == "S2C" {
			sawS2C = true
		}
		if p.DeviceID == "S2A" {
			sawS2A = true
		}
	}
	assert.True(t, sawS2C, "existing S2C must survive round-trip")
	assert.True(t, sawS2A, "existing S2A must survive round-trip")
}

// loadFileForErrorEstimateTest — собрать LicelFile из готового списка профилей,
// сериализовать в licel-файл и загрузить через LoadLicelFile, чтобы прогнать
// addErrorEstimateProfiles в реалистичных условиях.
func loadFileForErrorEstimateTest(t *testing.T, profiles LicelProfilesList) LicelFile {
	t.Helper()
	now := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	lf := LicelFile{
		MeasurementSite:       "Test",
		MeasurementStartTime:  now,
		MeasurementStopTime:   now.Add(time.Minute),
		AltitudeAboveSeaLevel: 10,
		Longitude:             0,
		Latitude:              0,
		Zenith:                0,
		Laser1NShots:          100,
		Laser1Freq:            10,
		NDatasets:             len(profiles),
		Profiles:              profiles,
	}
	tmpDir := t.TempDir()
	fname := filepath.Join(tmpDir, "src.dat")
	require.NoError(t, lf.Save(fname))

	loaded, err := LoadLicelFile(fname)
	require.NoError(t, err)
	return loaded
}
