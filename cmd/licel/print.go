package main

import (
	"fmt"
	"io"
	"math"
	"sort"
	"strings"

	"github.com/physicist2018/licelfile/v2/licelformat"
)

// printAverageReport выводит в w человекочитаемый отчёт по результату
// оптимального (обратно-дисперсионного) усреднения LicelPack.Average.
//
// Печатаются:
//  1. Метаданные усреднённого LicelFile.
//  2. Сводка по дисперсии: сколько и каких σ²-каналов (S2C/S2A/S2G) было
//     синтезировано, и суммарная σ² по всем бинам каждого канала.
//  3. По каждому профилю — заголовок (DeviceID, NCrate, Wavelength, Polarization,
//     Photon, NDataPoints, BinWidth) и базовые статистики Data
//     (min/max/mean/σ²). Для σ²-каналов (DeviceID ∈ {"S2C","S2A","S2G"})
//     печатается только средняя σ² (одинаково по бинам для S2A).
func printAverageReport(w io.Writer, avg licelformat.LicelFile) {
	fmt.Fprintln(w, "=== LicelPack.Average() report ===")

	// 1. Метаданные.
	fmt.Fprintf(w, "Site             : %s\n", avg.MeasurementSite)
	fmt.Fprintf(w, "Window start     : %s\n", avg.MeasurementStartTime.Format("2006-01-02 15:04:05 UTC"))
	fmt.Fprintf(w, "Window stop      : %s\n", avg.MeasurementStopTime.Format("2006-01-02 15:04:05 UTC"))
	fmt.Fprintf(w, "Altitude (m)     : %g\n", avg.AltitudeAboveSeaLevel)
	fmt.Fprintf(w, "Longitude (degE) : %g\n", avg.Longitude)
	fmt.Fprintf(w, "Latitude  (degN) : %g\n", avg.Latitude)
	fmt.Fprintf(w, "Zenith    (deg)  : %g\n", avg.Zenith)
	fmt.Fprintf(w, "Laser1           : nshots=%d  freq=%d Hz\n", avg.Laser1NShots, avg.Laser1Freq)
	fmt.Fprintf(w, "Laser2           : nshots=%d  freq=%d Hz\n", avg.Laser2NShots, avg.Laser2Freq)
	fmt.Fprintf(w, "Laser3           : nshots=%d  freq=%d Hz\n", avg.Laser3NShots, avg.Laser3Freq)
	fmt.Fprintf(w, "NDatasets        : %d\n", avg.NDatasets)
	fmt.Fprintf(w, "Profiles in pack : %d\n", len(avg.Profiles))

	// 2. Сводка по σ²-каналам.
	var (
		s2cCount, s2aCount, s2gCount int
		s2cSum, s2aSum, s2gSum       float64
		s2cMean, s2aMean, s2gMean    float64
		s2cBins, s2aBins, s2gBins    int
	)
	for _, pr := range avg.Profiles {
		switch pr.DeviceID {
		case "S2C":
			s2cCount++
			s2cBins += len(pr.Data)
			for _, v := range pr.Data {
				s2cSum += v
			}
		case "S2A":
			s2aCount++
			s2aBins += len(pr.Data)
			for _, v := range pr.Data {
				s2aSum += v
			}
		case "S2G":
			s2gCount++
			s2gBins += len(pr.Data)
			for _, v := range pr.Data {
				s2gSum += v
			}
		}
	}
	if s2cBins > 0 {
		s2cMean = s2cSum / float64(s2cBins)
	}
	if s2aBins > 0 {
		s2aMean = s2aSum / float64(s2aBins)
	}
	if s2gBins > 0 {
		s2gMean = s2gSum / float64(s2gBins)
	}
	fmt.Fprintln(w, "--- Variance channels synthesized ---")
	fmt.Fprintf(w, "S2C : %d profile(s), %d bins, sum σ² = %g, mean σ² = %g\n",
		s2cCount, s2cBins, s2cSum, s2cMean)
	fmt.Fprintf(w, "S2A : %d profile(s), %d bins, sum σ² = %g, mean σ² = %g\n",
		s2aCount, s2aBins, s2aSum, s2aMean)
	fmt.Fprintf(w, "S2G : %d profile(s), %d bins, sum σ² = %g, mean σ² = %g\n",
		s2gCount, s2gBins, s2gSum, s2gMean)

	// 3. Детальный обход профилей: сначала сигнальные (BC/BT/BG), затем σ².
	// Сортируем для стабильного вывода.
	profiles := make([]licelformat.LicelProfile, len(avg.Profiles))
	copy(profiles, avg.Profiles)
	sort.SliceStable(profiles, func(i, j int) bool {
		// Сначала по DeviceID (сигнал → σ²), затем по NCrate/Wavelength/Polarization.
		ri := signalRank(profiles[i].DeviceID)
		rj := signalRank(profiles[j].DeviceID)
		if ri != rj {
			return ri < rj
		}
		if profiles[i].NCrate != profiles[j].NCrate {
			return profiles[i].NCrate < profiles[j].NCrate
		}
		if profiles[i].Wavelength != profiles[j].Wavelength {
			return profiles[i].Wavelength < profiles[j].Wavelength
		}
		if profiles[i].Polarization != profiles[j].Polarization {
			return profiles[i].Polarization < profiles[j].Polarization
		}
		return profiles[i].DeviceID < profiles[j].DeviceID
	})

	fmt.Fprintln(w, "--- Profiles ---")
	for i, pr := range profiles {
		printProfile(w, i, pr)
	}
}

// signalRank: BC < BT < BG < S2C < S2A < S2G < прочее.
func signalRank(id string) int {
	switch id {
	case "BC":
		return 0
	case "BT":
		return 1
	case "BG":
		return 2
	case "S2C":
		return 3
	case "S2A":
		return 4
	case "S2G":
		return 5
	}
	if strings.HasPrefix(id, "S2") {
		return 5
	}
	return 6
}

func printProfile(w io.Writer, idx int, pr licelformat.LicelProfile) {
	isVariance := strings.HasPrefix(pr.DeviceID, "S2")
	fmt.Fprintf(w,
		"[%02d] device=%-3s crate=%d λ=%.1fnm pol=%-3s photon=%v npts=%d binw=%gm active=%v",
		idx,
		pr.DeviceID,
		pr.NCrate,
		pr.Wavelength,
		pr.Polarization,
		pr.Photon,
		pr.NDataPoints,
		pr.BinWidth,
		pr.Active,
	)
	if len(pr.Data) == 0 {
		fmt.Fprintln(w, " data=<empty>")
		return
	}

	min, max, mean := statsMinMaxMean(pr.Data)
	dataVar := statsVariance(pr.Data, mean)
	fmt.Fprintf(w, " min=%.4g max=%.4g mean=%.4g σ²_data=%.4g", min, max, mean, dataVar)

	if isVariance {
		// Для S2A σ² одинаково по бинам; для S2C/S2G — массив по бинам.
		// Печатаем mean/max по σ²-массиву.
		vMin, vMax, vMean := statsMinMaxMean(pr.Data)
		fmt.Fprintf(w, " | σ²-channel: mean=%.4g min=%.4g max=%.4g\n", vMean, vMin, vMax)
		return
	}
	fmt.Fprintln(w)
}

func statsMinMaxMean(data []float64) (min, max, mean float64) {
	if len(data) == 0 {
		return 0, 0, 0
	}
	min = data[0]
	max = data[0]
	var sum float64
	for _, v := range data {
		if math.IsNaN(v) {
			continue
		}
		if v < min {
			min = v
		}
		if v > max {
			max = v
		}
		sum += v
	}
	mean = sum / float64(len(data))
	return
}

func statsVariance(data []float64, mean float64) float64 {
	if len(data) == 0 {
		return 0
	}
	var s float64
	for _, v := range data {
		if math.IsNaN(v) {
			continue
		}
		d := v - mean
		s += d * d
	}
	return s / float64(len(data))
}
