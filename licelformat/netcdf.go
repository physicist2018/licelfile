package licelformat

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"time"

	netcdf3 "github.com/physicist2018/netcdf3-go"
)

// ─── helpers for building variable attributes ───────────────────────────────

// putAttrStr stores a Char attribute (text) on the given variable.
func putAttrStr(f *netcdf3.File, varName, name, value string) error {
	return f.PutVarAttr(varName, name, netcdf3.Char, value)
}

// putAttrFloat64 stores a Double attribute on the given variable.
func putAttrFloat64(f *netcdf3.File, varName, name string, value float64) error {
	return f.PutVarAttr(varName, name, netcdf3.Double, value)
}

// putAttrInt32 stores an Int attribute on the given variable.
func putAttrInt32(f *netcdf3.File, varName, name string, value int32) error {
	return f.PutVarAttr(varName, name, netcdf3.Int, value)
}

// ─── SaveToNetCDF3 – saves LicelPack as NetCDF3 (CDF 64-bit) ────────────────
//
// Schema (CF-1.8, matching Python reference):
//
//	Global attrs: Conventions, source
//	Dimensions:   file, profile, range
//	Coordinate:   range (float64, meters)
//	File vars:    file_name, site, start_time, stop_time, longitude, latitude,
//	              altitude, zenith, laser{1,2,3}_{nshots,freq}, ndatasets
//	Profile vars: file_index, wavelength, polarization, bin_width, nshots,
//	              device_id, is_photon, discr_level, adc_bits, active,
//	              laser_type, high_voltage, bin_shift, dec_bin_shift,
//	              n_crate, npoints
//	Data:         signal (profile × range, float64, NaN-padded)
func (lp *LicelPack) SaveToNetCDF3(fname string) error {
	nfiles := len(lp.Data)
	if nfiles == 0 {
		return fmt.Errorf("cannot save an empty LicelPack to NetCDF")
	}

	// Sorted keys for deterministic ordering.
	fileKeys := make([]string, 0, nfiles)
	for k := range lp.Data {
		fileKeys = append(fileKeys, k)
	}
	sort.Strings(fileKeys)

	// Build flat profile list and determine max range.
	type flatEntry struct {
		fileIdx int
		profile LicelProfile
	}
	var flat []flatEntry
	maxRange := 0

	for fIdx, k := range fileKeys {
		lf := lp.Data[k]
		for _, pr := range lf.Profiles {
			flat = append(flat, flatEntry{fileIdx: fIdx, profile: pr})
			if pr.NDataPoints > maxRange {
				maxRange = pr.NDataPoints
			}
		}
	}

	nprofiles := len(flat)
	if nprofiles == 0 {
		return fmt.Errorf("no profiles in the pack")
	}

	f, err := netcdf3.Create(fname)
	if err != nil {
		return fmt.Errorf("creating netcdf3 file: %w", err)
	}
	defer f.Close()

	// --- Global attributes ---
	if err := f.PutAttr("Conventions", netcdf3.Char, "CF-1.8"); err != nil {
		return fmt.Errorf("global attribute Conventions: %w", err)
	}
	if err := f.PutAttr("source", netcdf3.Char, "licelformat v1"); err != nil {
		return fmt.Errorf("global attribute source: %w", err)
	}
	if err := f.PutAttr("licelformat_version", netcdf3.Int, int32(1)); err != nil {
		return fmt.Errorf("global attribute licelformat_version: %w", err)
	}

	// --- Dimensions ---
	if _, err := f.DefDim("file", nfiles); err != nil {
		return fmt.Errorf("define dim file: %w", err)
	}
	if _, err := f.DefDim("profile", nprofiles); err != nil {
		return fmt.Errorf("define dim profile: %w", err)
	}
	if _, err := f.DefDim("range", maxRange); err != nil {
		return fmt.Errorf("define dim range: %w", err)
	}

	dimFile := []string{"file"}
	dimProfile := []string{"profile"}
	dimRange := []string{"range"}
	dimStringFile := []string{"file", "string_length"}
	dimStringProfile := []string{"profile", "string_length"}
	dimSignal := []string{"profile", "range"}

	// --- File-level slices ---
	filenames := make([]string, nfiles)
	sites := make([]string, nfiles)
	startTimes := make([]float64, nfiles)
	stopTimes := make([]float64, nfiles)
	altitudes := make([]float64, nfiles)
	longitudes := make([]float64, nfiles)
	latitudes := make([]float64, nfiles)
	zeniths := make([]float64, nfiles)
	l1ns := make([]int32, nfiles)
	l1f := make([]int32, nfiles)
	l2ns := make([]int32, nfiles)
	l2f := make([]int32, nfiles)
	l3ns := make([]int32, nfiles)
	l3f := make([]int32, nfiles)
	ndss := make([]int32, nfiles)

	for i, k := range fileKeys {
		lf := lp.Data[k]
		filenames[i] = k
		sites[i] = lf.MeasurementSite
		startTimes[i] = float64(lf.MeasurementStartTime.Unix())
		stopTimes[i] = float64(lf.MeasurementStopTime.Unix())
		altitudes[i] = lf.AltitudeAboveSeaLevel
		longitudes[i] = lf.Longitude
		latitudes[i] = lf.Latitude
		zeniths[i] = lf.Zenith
		l1ns[i] = int32(lf.Laser1NShots)
		l1f[i] = int32(lf.Laser1Freq)
		l2ns[i] = int32(lf.Laser2NShots)
		l2f[i] = int32(lf.Laser2Freq)
		l3ns[i] = int32(lf.Laser3NShots)
		l3f[i] = int32(lf.Laser3Freq)
		ndss[i] = int32(lf.NDatasets)
	}

	// --- Profile-level slices ---
	fileIdxs := make([]int32, nprofiles)
	wavelengths := make([]float64, nprofiles)
	polarizations := make([]string, nprofiles)
	binWidths := make([]float64, nprofiles)
	nshots := make([]int32, nprofiles)
	deviceIDs := make([]string, nprofiles)
	isPhotons := make([]int32, nprofiles)
	discrLevels := make([]float64, nprofiles)
	adcBits := make([]int32, nprofiles)
	actives := make([]int32, nprofiles)
	laserTypes := make([]int32, nprofiles)
	highVoltages := make([]int32, nprofiles)
	binShifts := make([]int32, nprofiles)
	decBinShifts := make([]int32, nprofiles)
	nCrates := make([]int32, nprofiles)
	npoints := make([]int32, nprofiles)
	reserved0 := make([]int32, nprofiles)
	reserved1 := make([]int32, nprofiles)
	reserved2 := make([]int32, nprofiles)

	for j, fe := range flat {
		fileIdxs[j] = int32(fe.fileIdx)
		wavelengths[j] = fe.profile.Wavelength
		polarizations[j] = fe.profile.Polarization
		binWidths[j] = fe.profile.BinWidth
		nshots[j] = int32(fe.profile.NShots)
		deviceIDs[j] = fe.profile.DeviceID
		isPhotons[j] = btoi32(fe.profile.Photon)
		discrLevels[j] = fe.profile.DiscrLevel
		adcBits[j] = int32(fe.profile.AdcBits)
		actives[j] = btoi32(fe.profile.Active)
		laserTypes[j] = int32(fe.profile.LaserType)
		highVoltages[j] = int32(fe.profile.HighVoltage)
		binShifts[j] = int32(fe.profile.BinShift)
		decBinShifts[j] = int32(fe.profile.DecBinShift)
		nCrates[j] = int32(fe.profile.NCrate)
		npoints[j] = int32(fe.profile.NDataPoints)
		reserved0[j] = int32(fe.profile.Reserved[0])
		reserved1[j] = int32(fe.profile.Reserved[1])
		reserved2[j] = int32(fe.profile.Reserved[2])
	}

	// --- Dimensions (string_length) ---
	// string_length holds the widest string across our string-valued
	// variables. We use a single width per file so every char-array
	// variable can share the same secondary dim — this matches the
	// schema produced by the previous NetCDF library.
	strWidth := 1
	for _, s := range append(append(append(filenames, sites...), polarizations...), deviceIDs...) {
		if len(s) > strWidth {
			strWidth = len(s)
		}
	}
	if _, err := f.DefDim("string_length", strWidth); err != nil {
		return fmt.Errorf("define dim string_length: %w", err)
	}

	// --- Signal: 2D NaN-padded ---
	signal := make([][]float64, nprofiles)
	for j, fe := range flat {
		row := make([]float64, maxRange)
		for k := range row {
			row[k] = math.NaN()
		}
		for k, v := range fe.profile.Data {
			row[k] = v
		}
		signal[j] = row
	}

	// --- Range coordinate ---
	firstBW := float64(7.5)
	if len(flat) > 0 {
		firstBW = flat[0].profile.BinWidth
	}
	rangeVals := make([]float64, maxRange)
	for k := 0; k < maxRange; k++ {
		rangeVals[k] = float64(k) * firstBW
	}

	// ── File-level variables ──────────────────────────────────────────────────

	if err := defineStrVar(f, "file_name", netcdf3.Char, dimStringFile, "original file name"); err != nil {
		return err
	}
	if err := defineStrVar(f, "site", netcdf3.Char, dimStringFile, "measurement site"); err != nil {
		return err
	}
	if err := defineFloatVarWithCalendar(f, "start_time", dimFile,
		"measurement start time", "seconds since 1970-01-01 00:00:00 UTC"); err != nil {
		return err
	}
	if err := defineFloatVarWithCalendar(f, "stop_time", dimFile,
		"measurement stop time", "seconds since 1970-01-01 00:00:00 UTC"); err != nil {
		return err
	}
	if err := defineFloatVar(f, "longitude", dimFile, "longitude", "degrees_east"); err != nil {
		return err
	}
	if err := defineFloatVar(f, "latitude", dimFile, "latitude", "degrees_north"); err != nil {
		return err
	}
	if err := defineFloatVar(f, "altitude", dimFile, "lidar altitude above sea level", "meters"); err != nil {
		return err
	}
	if err := defineFloatVar(f, "zenith", dimFile, "zenith angle", "degrees"); err != nil {
		return err
	}
	if err := defineIntVar(f, "laser1_nshots", dimFile, "laser 1 number of shots", ""); err != nil {
		return err
	}
	if err := defineIntVar(f, "laser1_freq", dimFile, "laser 1 frequency", "Hz"); err != nil {
		return err
	}
	if err := defineIntVar(f, "laser2_nshots", dimFile, "laser 2 number of shots", ""); err != nil {
		return err
	}
	if err := defineIntVar(f, "laser2_freq", dimFile, "laser 2 frequency", "Hz"); err != nil {
		return err
	}
	if err := defineIntVar(f, "laser3_nshots", dimFile, "laser 3 number of shots", ""); err != nil {
		return err
	}
	if err := defineIntVar(f, "laser3_freq", dimFile, "laser 3 frequency", "Hz"); err != nil {
		return err
	}
	if err := defineIntVar(f, "ndatasets", dimFile, "number of datasets (profiles) per file", ""); err != nil {
		return err
	}

	// ── Profile-level variables ───────────────────────────────────────────────

	if err := defineIntVar(f, "file_index", dimProfile, "index of the parent file", ""); err != nil {
		return err
	}
	if err := defineFloatVar(f, "wavelength", dimProfile, "laser wavelength", "nanometers"); err != nil {
		return err
	}
	if err := defineStrVar(f, "polarization", netcdf3.Char, dimStringProfile, "polarization channel"); err != nil {
		return err
	}
	if err := defineFloatVar(f, "bin_width", dimProfile, "range bin width", "meters"); err != nil {
		return err
	}
	if err := defineIntVar(f, "nshots", dimProfile, "number of laser shots", ""); err != nil {
		return err
	}
	if err := defineStrVar(f, "device_id", netcdf3.Char, dimStringProfile, "device identifier"); err != nil {
		return err
	}
	if err := defineIntVarWithFlags(f, "is_photon", dimProfile,
		"photon counting channel flag", ""); err != nil {
		return err
	}
	if err := defineFloatVar(f, "discr_level", dimProfile, "discriminator level", "millivolts"); err != nil {
		return err
	}
	if err := defineIntVar(f, "adc_bits", dimProfile, "ADC resolution", ""); err != nil {
		return err
	}
	if err := defineIntVar(f, "active", dimProfile, "channel active flag", ""); err != nil {
		return err
	}
	if err := defineIntVar(f, "laser_type", dimProfile, "laser index", ""); err != nil {
		return err
	}
	if err := defineIntVar(f, "high_voltage", dimProfile, "PMT high voltage", "volts"); err != nil {
		return err
	}
	if err := defineIntVar(f, "bin_shift", dimProfile, "", ""); err != nil {
		return err
	}
	if err := defineIntVar(f, "dec_bin_shift", dimProfile, "", ""); err != nil {
		return err
	}
	if err := defineIntVar(f, "n_crate", dimProfile, "", ""); err != nil {
		return err
	}
	if err := defineIntVar(f, "reserved_0", dimProfile, "", ""); err != nil {
		return err
	}
	if err := defineIntVar(f, "reserved_1", dimProfile, "", ""); err != nil {
		return err
	}
	if err := defineIntVar(f, "reserved_2", dimProfile, "", ""); err != nil {
		return err
	}
	if err := defineIntVar(f, "npoints", dimProfile, "number of valid data points", ""); err != nil {
		return err
	}

	// ── Range coordinate ──────────────────────────────────────────────────────

	if err := defineFloatVar(f, "range", dimRange, "range from lidar", "meters"); err != nil {
		return err
	}

	// ── Signal (2D) ───────────────────────────────────────────────────────────

	if _, err := f.DefVar("signal", netcdf3.Double, dimSignal); err != nil {
		return fmt.Errorf("define signal: %w", err)
	}
	if err := putAttrStr(f, "signal", "long_name", "lidar signal"); err != nil {
		return err
	}
	if err := putAttrStr(f, "signal", "units", "millivolts"); err != nil {
		return err
	}
	if err := putAttrFloat64(f, "signal", "FillValue", math.NaN()); err != nil {
		return err
	}
	if err := putAttrStr(f, "signal", "cell_methods", "range: mean"); err != nil {
		return err
	}

	// --- Write data ---
	if err := writeChar2D(f, "file_name", filenames, nfiles, strWidth); err != nil {
		return err
	}
	if err := writeChar2D(f, "site", sites, nfiles, strWidth); err != nil {
		return err
	}
	if err := f.WriteVar("start_time", startTimes); err != nil {
		return fmt.Errorf("write start_time: %w", err)
	}
	if err := f.WriteVar("stop_time", stopTimes); err != nil {
		return fmt.Errorf("write stop_time: %w", err)
	}
	if err := f.WriteVar("longitude", longitudes); err != nil {
		return fmt.Errorf("write longitude: %w", err)
	}
	if err := f.WriteVar("latitude", latitudes); err != nil {
		return fmt.Errorf("write latitude: %w", err)
	}
	if err := f.WriteVar("altitude", altitudes); err != nil {
		return fmt.Errorf("write altitude: %w", err)
	}
	if err := f.WriteVar("zenith", zeniths); err != nil {
		return fmt.Errorf("write zenith: %w", err)
	}
	if err := f.WriteVar("laser1_nshots", l1ns); err != nil {
		return fmt.Errorf("write laser1_nshots: %w", err)
	}
	if err := f.WriteVar("laser1_freq", l1f); err != nil {
		return fmt.Errorf("write laser1_freq: %w", err)
	}
	if err := f.WriteVar("laser2_nshots", l2ns); err != nil {
		return fmt.Errorf("write laser2_nshots: %w", err)
	}
	if err := f.WriteVar("laser2_freq", l2f); err != nil {
		return fmt.Errorf("write laser2_freq: %w", err)
	}
	if err := f.WriteVar("laser3_nshots", l3ns); err != nil {
		return fmt.Errorf("write laser3_nshots: %w", err)
	}
	if err := f.WriteVar("laser3_freq", l3f); err != nil {
		return fmt.Errorf("write laser3_freq: %w", err)
	}
	if err := f.WriteVar("ndatasets", ndss); err != nil {
		return fmt.Errorf("write ndatasets: %w", err)
	}

	if err := f.WriteVar("file_index", fileIdxs); err != nil {
		return fmt.Errorf("write file_index: %w", err)
	}
	if err := f.WriteVar("wavelength", wavelengths); err != nil {
		return fmt.Errorf("write wavelength: %w", err)
	}
	if err := writeChar2D(f, "polarization", polarizations, nprofiles, strWidth); err != nil {
		return err
	}
	if err := f.WriteVar("bin_width", binWidths); err != nil {
		return fmt.Errorf("write bin_width: %w", err)
	}
	if err := f.WriteVar("nshots", nshots); err != nil {
		return fmt.Errorf("write nshots: %w", err)
	}
	if err := writeChar2D(f, "device_id", deviceIDs, nprofiles, strWidth); err != nil {
		return err
	}
	if err := f.WriteVar("is_photon", isPhotons); err != nil {
		return fmt.Errorf("write is_photon: %w", err)
	}
	if err := f.WriteVar("discr_level", discrLevels); err != nil {
		return fmt.Errorf("write discr_level: %w", err)
	}
	if err := f.WriteVar("adc_bits", adcBits); err != nil {
		return fmt.Errorf("write adc_bits: %w", err)
	}
	if err := f.WriteVar("active", actives); err != nil {
		return fmt.Errorf("write active: %w", err)
	}
	if err := f.WriteVar("laser_type", laserTypes); err != nil {
		return fmt.Errorf("write laser_type: %w", err)
	}
	if err := f.WriteVar("high_voltage", highVoltages); err != nil {
		return fmt.Errorf("write high_voltage: %w", err)
	}
	if err := f.WriteVar("bin_shift", binShifts); err != nil {
		return fmt.Errorf("write bin_shift: %w", err)
	}
	if err := f.WriteVar("dec_bin_shift", decBinShifts); err != nil {
		return fmt.Errorf("write dec_bin_shift: %w", err)
	}
	if err := f.WriteVar("n_crate", nCrates); err != nil {
		return fmt.Errorf("write n_crate: %w", err)
	}
	if err := f.WriteVar("reserved_0", reserved0); err != nil {
		return fmt.Errorf("write reserved_0: %w", err)
	}
	if err := f.WriteVar("reserved_1", reserved1); err != nil {
		return fmt.Errorf("write reserved_1: %w", err)
	}
	if err := f.WriteVar("reserved_2", reserved2); err != nil {
		return fmt.Errorf("write reserved_2: %w", err)
	}
	if err := f.WriteVar("npoints", npoints); err != nil {
		return fmt.Errorf("write npoints: %w", err)
	}

	if err := f.WriteVar("range", rangeVals); err != nil {
		return fmt.Errorf("write range: %w", err)
	}

	if err := f.WriteVarN("signal", signal); err != nil {
		return fmt.Errorf("write signal: %w", err)
	}

	if err := f.Write(); err != nil {
		return fmt.Errorf("finalise netcdf3 file: %w", err)
	}
	return nil
}

// ─── variable-adding helpers ─────────────────────────────────────────────────

// defineStrVar declares a Char (text) variable and attaches long_name.
func defineStrVar(f *netcdf3.File, name string, _ netcdf3.Type, dims []string, longName string) error {
	if _, err := f.DefVar(name, netcdf3.Char, dims); err != nil {
		return fmt.Errorf("define %s: %w", name, err)
	}
	if err := putAttrStr(f, name, "long_name", longName); err != nil {
		return fmt.Errorf("%s attrs: %w", name, err)
	}
	return nil
}

// defineFloatVar declares a Double variable with long_name, units, FillValue=NaN.
func defineFloatVar(f *netcdf3.File, name string, dims []string, longName, units string) error {
	if _, err := f.DefVar(name, netcdf3.Double, dims); err != nil {
		return fmt.Errorf("define %s: %w", name, err)
	}
	if err := putAttrStr(f, name, "long_name", longName); err != nil {
		return fmt.Errorf("%s attrs: %w", name, err)
	}
	if units != "" {
		if err := putAttrStr(f, name, "units", units); err != nil {
			return fmt.Errorf("%s attrs: %w", name, err)
		}
	}
	if err := putAttrFloat64(f, name, "FillValue", math.NaN()); err != nil {
		return fmt.Errorf("%s attrs: %w", name, err)
	}
	return nil
}

// defineIntVar declares an Int variable with long_name, units (optional), FillValue=-1.
func defineIntVar(f *netcdf3.File, name string, dims []string, longName, units string) error {
	if _, err := f.DefVar(name, netcdf3.Int, dims); err != nil {
		return fmt.Errorf("define %s: %w", name, err)
	}
	if err := putAttrStr(f, name, "long_name", longName); err != nil {
		return fmt.Errorf("%s attrs: %w", name, err)
	}
	if units != "" {
		if err := putAttrStr(f, name, "units", units); err != nil {
			return fmt.Errorf("%s attrs: %w", name, err)
		}
	}
	if err := putAttrInt32(f, name, "FillValue", int32(-1)); err != nil {
		return fmt.Errorf("%s attrs: %w", name, err)
	}
	return nil
}

// defineFloatVarWithCalendar declares a Double variable with calendar attribute.
func defineFloatVarWithCalendar(f *netcdf3.File, name string, dims []string, longName, units string) error {
	if _, err := f.DefVar(name, netcdf3.Double, dims); err != nil {
		return fmt.Errorf("define %s: %w", name, err)
	}
	if err := putAttrStr(f, name, "long_name", longName); err != nil {
		return fmt.Errorf("%s attrs: %w", name, err)
	}
	if err := putAttrStr(f, name, "units", units); err != nil {
		return fmt.Errorf("%s attrs: %w", name, err)
	}
	if err := putAttrStr(f, name, "calendar", "standard"); err != nil {
		return fmt.Errorf("%s attrs: %w", name, err)
	}
	if err := putAttrFloat64(f, name, "FillValue", math.NaN()); err != nil {
		return fmt.Errorf("%s attrs: %w", name, err)
	}
	return nil
}

// defineIntVarWithFlags declares an Int variable with flag_values / flag_meanings.
func defineIntVarWithFlags(f *netcdf3.File, name string, dims []string, longName, units string) error {
	if _, err := f.DefVar(name, netcdf3.Int, dims); err != nil {
		return fmt.Errorf("define %s: %w", name, err)
	}
	if err := putAttrStr(f, name, "long_name", longName); err != nil {
		return fmt.Errorf("%s attrs: %w", name, err)
	}
	if units != "" {
		if err := putAttrStr(f, name, "units", units); err != nil {
			return fmt.Errorf("%s attrs: %w", name, err)
		}
	}
	if err := putAttrInt32(f, name, "FillValue", int32(-1)); err != nil {
		return fmt.Errorf("%s attrs: %w", name, err)
	}
	if err := putAttrStr(f, name, "flag_values", "0, 1"); err != nil {
		return fmt.Errorf("%s attrs: %w", name, err)
	}
	if err := putAttrStr(f, name, "flag_meanings", "analog photon_counting"); err != nil {
		return fmt.Errorf("%s attrs: %w", name, err)
	}
	return nil
}

// writeChar2D writes a []string as a 2-D Char variable (rows × width).
// Each row is padded with zero bytes. The variable must have been
// declared with dims {nrows, string_length} before calling this helper.
func writeChar2D(f *netcdf3.File, name string, values []string, nrows, width int) error {
	flat := make([]int8, nrows*width)
	for i, s := range values {
		for j := 0; j < width; j++ {
			var ch byte
			if j < len(s) {
				ch = s[j]
			}
			flat[i*width+j] = int8(ch)
		}
	}
	return f.WriteVar(name, flat)
}

// ─── LoadLicelPackFromNetCDF3 – loads from NetCDF3 (CDF) ─────────────────────

func LoadLicelPackFromNetCDF3(fname string) (*LicelPack, error) {
	f, err := netcdf3.Open(fname)
	if err != nil {
		return nil, fmt.Errorf("opening netcdf3 file: %w", err)
	}
	defer f.Close()

	// --- Read dimensions ---
	fileDim, ok := f.Dim("file")
	if !ok {
		return nil, fmt.Errorf("missing dimension \"file\"")
	}
	if fileDim.Len == 0 {
		return &LicelPack{
			Data: make(map[string]LicelFile),
		}, nil
	}
	nfiles := fileDim.Len

	profDim, ok := f.Dim("profile")
	if !ok {
		return nil, fmt.Errorf("missing dimension \"profile\"")
	}
	nprofiles := profDim.Len

	// --- Read file-level variables ---
	filenames, err := readCharStrings(f, "file_name", nfiles)
	if err != nil {
		return nil, err
	}
	sites, err := readCharStrings(f, "site", nfiles)
	if err != nil {
		return nil, err
	}
	startTimes, err := readFloat64s(f, "start_time", nfiles)
	if err != nil {
		return nil, err
	}
	stopTimes, err := readFloat64s(f, "stop_time", nfiles)
	if err != nil {
		return nil, err
	}
	altitudes, err := readFloat64s(f, "altitude", nfiles)
	if err != nil {
		return nil, err
	}
	longitudes, err := readFloat64s(f, "longitude", nfiles)
	if err != nil {
		return nil, err
	}
	latitudes, err := readFloat64s(f, "latitude", nfiles)
	if err != nil {
		return nil, err
	}
	zeniths, err := readFloat64s(f, "zenith", nfiles)
	if err != nil {
		return nil, err
	}
	l1ns, err := readInt32s(f, "laser1_nshots", nfiles)
	if err != nil {
		return nil, err
	}
	l1f, err := readInt32s(f, "laser1_freq", nfiles)
	if err != nil {
		return nil, err
	}
	l2ns, err := readInt32s(f, "laser2_nshots", nfiles)
	if err != nil {
		return nil, err
	}
	l2f, err := readInt32s(f, "laser2_freq", nfiles)
	if err != nil {
		return nil, err
	}
	l3ns, err := readInt32s(f, "laser3_nshots", nfiles)
	if err != nil {
		return nil, err
	}
	l3f, err := readInt32s(f, "laser3_freq", nfiles)
	if err != nil {
		return nil, err
	}
	ndss, err := readInt32s(f, "ndatasets", nfiles)
	if err != nil {
		return nil, err
	}

	// --- Read profile-level variables ---
	fileIdxs, err := readInt32s(f, "file_index", nprofiles)
	if err != nil {
		return nil, err
	}
	wavelengths, err := readFloat64s(f, "wavelength", nprofiles)
	if err != nil {
		return nil, err
	}
	polarizations, err := readCharStrings(f, "polarization", nprofiles)
	if err != nil {
		return nil, err
	}
	binWidths, err := readFloat64s(f, "bin_width", nprofiles)
	if err != nil {
		return nil, err
	}
	nshots, err := readInt32s(f, "nshots", nprofiles)
	if err != nil {
		return nil, err
	}
	deviceIDs, err := readCharStrings(f, "device_id", nprofiles)
	if err != nil {
		return nil, err
	}
	isPhotons, err := readInt32s(f, "is_photon", nprofiles)
	if err != nil {
		return nil, err
	}
	discrLevels, err := readFloat64s(f, "discr_level", nprofiles)
	if err != nil {
		return nil, err
	}
	adcBits, err := readInt32s(f, "adc_bits", nprofiles)
	if err != nil {
		return nil, err
	}
	actives, err := readInt32s(f, "active", nprofiles)
	if err != nil {
		return nil, err
	}
	laserTypes, err := readInt32s(f, "laser_type", nprofiles)
	if err != nil {
		return nil, err
	}
	highVoltages, err := readInt32s(f, "high_voltage", nprofiles)
	if err != nil {
		return nil, err
	}
	binShifts, err := readInt32s(f, "bin_shift", nprofiles)
	if err != nil {
		return nil, err
	}
	decBinShifts, err := readInt32s(f, "dec_bin_shift", nprofiles)
	if err != nil {
		return nil, err
	}
	nCrates, err := readInt32s(f, "n_crate", nprofiles)
	if err != nil {
		return nil, err
	}
	npoints, err := readInt32s(f, "npoints", nprofiles)
	if err != nil {
		return nil, err
	}
	reserved0, err := readInt32s(f, "reserved_0", nprofiles)
	if err != nil {
		return nil, err
	}
	reserved1, err := readInt32s(f, "reserved_1", nprofiles)
	if err != nil {
		return nil, err
	}
	reserved2, err := readInt32s(f, "reserved_2", nprofiles)
	if err != nil {
		return nil, err
	}

	// --- Read signal (2D: profile × range) ---
	var signalRows [][]float64
	if err := f.ReadVarN("signal", &signalRows); err != nil {
		return nil, fmt.Errorf("reading signal: %w", err)
	}

	// --- Build LicelPack ---
	fileMap := make(map[int32]*LicelFile, nfiles)
	var fileOrder []int32

	for fi := int32(0); fi < int32(nfiles); fi++ {
		i := int(fi)
		fts := time.Unix(int64(startTimes[i]), 0)
		fto := time.Unix(int64(stopTimes[i]), 0)

		lf := LicelFile{
			MeasurementSite:       sites[i],
			MeasurementStartTime:  fts,
			MeasurementStopTime:   fto,
			AltitudeAboveSeaLevel: altitudes[i],
			Longitude:             longitudes[i],
			Latitude:              latitudes[i],
			Zenith:                zeniths[i],
			Laser1NShots:          int(l1ns[i]),
			Laser1Freq:            int(l1f[i]),
			Laser2NShots:          int(l2ns[i]),
			Laser2Freq:            int(l2f[i]),
			Laser3NShots:          int(l3ns[i]),
			Laser3Freq:            int(l3f[i]),
			NDatasets:             int(ndss[i]),
			FileLoaded:            true,
			Profiles:              make(LicelProfilesList, 0),
		}
		fileMap[fi] = &lf
		fileOrder = append(fileOrder, fi)
	}

	// Fill profiles from 2D signal
	for j := 0; j < int(nprofiles); j++ {
		fi := fileIdxs[j]
		lf, ok := fileMap[fi]
		if !ok {
			continue
		}

		np := int(npoints[j])
		data := make([]float64, np)
		if j < len(signalRows) {
			for k := 0; k < np && k < len(signalRows[j]); k++ {
				data[k] = signalRows[j][k]
			}
		}

		pr := LicelProfile{
			Active:       actives[j] != 0,
			Photon:       isPhotons[j] != 0,
			LaserType:    int(laserTypes[j]),
			NDataPoints:  np,
			Reserved:     [3]int{int(reserved0[j]), int(reserved1[j]), int(reserved2[j])},
			HighVoltage:  int(highVoltages[j]),
			BinWidth:     binWidths[j],
			Wavelength:   wavelengths[j],
			Polarization: polarizations[j],
			BinShift:     int(binShifts[j]),
			DecBinShift:  int(decBinShifts[j]),
			AdcBits:      int(adcBits[j]),
			NShots:       int(nshots[j]),
			DiscrLevel:   discrLevels[j],
			DeviceID:     deviceIDs[j],
			NCrate:       int(nCrates[j]),
			Data:         data,
		}
		lf.Profiles = append(lf.Profiles, pr)
	}

	// Compute pack StartTime / StopTime from file min/max
	var packStart, packStop time.Time
	for _, lf := range fileMap {
		if packStart.IsZero() || lf.MeasurementStartTime.Before(packStart) {
			packStart = lf.MeasurementStartTime
		}
		if packStop.IsZero() || lf.MeasurementStopTime.After(packStop) {
			packStop = lf.MeasurementStopTime
		}
	}

	result := &LicelPack{
		StartTime: packStart,
		StopTime:  packStop,
		Data:      make(map[string]LicelFile, len(fileMap)),
	}
	for fi, lf := range fileMap {
		lf.NDatasets = len(lf.Profiles)
		fname := filenames[int(fi)]
		result.Data[fname] = *lf
	}

	return result, nil
}

// ─── utility helpers ─────────────────────────────────────────────────────────

func btoi32(b bool) int32 {
	if b {
		return 1
	}
	return 0
}

// readCharStrings reads a 2-D Char variable (rows × width) and decodes
// each row as a Go string. Trailing zero bytes are trimmed. If the
// variable is missing, a zero-length string per requested record is
// returned (matching the previous library's behaviour).
func readCharStrings(f *netcdf3.File, name string, nstrings int) ([]string, error) {
	v, ok := f.Var(name)
	if !ok || v == nil {
		out := make([]string, nstrings)
		return out, nil
	}
	if nstrings == 0 {
		return []string{}, nil
	}
	total := v.Size()
	width := total / nstrings
	if width == 0 {
		width = 1
	}
	buf := make([]int8, total)
	if err := f.Read(v, &buf); err != nil {
		return nil, fmt.Errorf("reading %s: %w", name, err)
	}
	out := make([]string, nstrings)
	for i := 0; i < nstrings; i++ {
		lo := i * width
		hi := lo + width
		if hi > len(buf) {
			hi = len(buf)
		}
		// trim trailing zero bytes (NetCDF C-string convention).
		end := hi
		for end > lo && buf[end-1] == 0 {
			end--
		}
		b := make([]byte, end-lo)
		for k := 0; k < end-lo; k++ {
			b[k] = byte(buf[lo+k])
		}
		out[i] = string(b)
	}
	return out, nil
}

// readFloat64s reads a Double variable of the given element count.
func readFloat64s(f *netcdf3.File, name string, size int) ([]float64, error) {
	v, ok := f.Var(name)
	if !ok || v == nil {
		return make([]float64, size), nil
	}
	out := make([]float64, v.Size())
	if err := f.Read(v, &out); err != nil {
		// Fall back to a sized slice if v.Size() doesn't match.
		if errors.Is(err, netcdf3.ErrShapeMismatch) {
			out = make([]float64, size)
			if err := f.ReadAt(v, &out, 0); err != nil {
				return nil, fmt.Errorf("reading %s: %w", name, err)
			}
			return out, nil
		}
		return nil, fmt.Errorf("reading %s: %w", name, err)
	}
	return out, nil
}

// readInt32s reads an Int variable of the given element count.
func readInt32s(f *netcdf3.File, name string, size int) ([]int32, error) {
	v, ok := f.Var(name)
	if !ok || v == nil {
		return make([]int32, size), nil
	}
	out := make([]int32, v.Size())
	if err := f.Read(v, &out); err != nil {
		if errors.Is(err, netcdf3.ErrShapeMismatch) {
			out = make([]int32, size)
			if err := f.ReadAt(v, &out, 0); err != nil {
				return nil, fmt.Errorf("reading %s: %w", name, err)
			}
			return out, nil
		}
		return nil, fmt.Errorf("reading %s: %w", name, err)
	}
	return out, nil
}
