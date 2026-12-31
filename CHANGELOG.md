# v2.0.0 — refactor/licelformat

## Changelog

## [v2.10.0] — 2026-12-31

### Added

- **`LicelPack.Average(dt1, dt2 time.Time, opts ...AverageOption) (LicelFile, error)`** —
  возвращает один `LicelFile`, полученный оптимальным (по обратной дисперсии) усреднением
  всех файлов пака, чьи интервалы измерения `[start, stop]` пересекаются с `[dt1, dt2]`.
  Каналы усредняются по ключу `(DeviceID ∈ {BC, BT, BG}, Wavelength, Polarization, NCrate)`.
  Метаданные усреднённого файла (сайт, координаты, лазеры, Zenith) берутся из первого
  файла в окне; при расхождении — ошибка. Дисперсия усреднённого сигнала σ²_avg = 1 / Σ(1/σ²_i).
  К усреднённому сигналу синтезируются `S2C`/`S2A`/`S2G` по правилам v2.8.0/v2.9.0.

### Added (cont.)

- **`AverageStrategy`**, **`AverageOption`**, **`WithStrategy(...)`** —
  управление источником σ² для весов при усреднении:
  - `AverageStrategyRecompute` (по умолчанию): σ² для весов всегда пересчитывается
    из модельных предположений — Poisson для BC, глобальная выборочная дисперсия для BT,
    оптимальная по (BC, BT) для BG.
  - `AverageStrategyPropagate`: если у файла есть парный S2C/S2A/S2G, его σ²
    используется как вес; иначе — fallback к `Recompute`.

## [v2.9.0] — 2026-12-31

### Changed

- **`LicelFile.Glue`** теперь возвращает `[2]LicelProfile` вместо `LicelProfile`:
  `glued[0]` — склеенный сигнал `BG`, `glued[1]` — дисперсия `S2G`.
  Сигнатура: `func (lf *LicelFile) Glue(wvl, h1, h2 float64, polarization string) ([2]LicelProfile, error)`.
  **Это ломающее изменение API**: замените `bg, err := lf.Glue(...)` на
  `glued, err := lf.Glue(...); bg, s2g := glued[0], glued[1]`.
- **Формула склейки в зоне `[idx1, idx2]`** изменена с равновесной
  `0.5·(analog + k·photon)` на оптимальную (Cunningham, 1969) с весами,
  обратными дисперсиям:
  ```
  BG[i]  = (σ²_b·a_i + σ²_a·b_i) / (σ²_a + σ²_b)
  S2G[i] = (σ²_a·σ²_b) / (σ²_a + σ²_b)
  ```
  где `a_i = analog.Data[i]`, `b_i = k·photon.Data[i]`,
  `σ²_a` — глобальная дисперсия аналогового сигнала (последние `S2A_WINDOW` точек),
  `σ²_b = k² · σ²_photon[i]` (Poisson: `σ²_photon[i] = max(0, photon.Data[i]/scaleFactor(photon)) · scaleFactor²`).
  Вне зоны склейки: `h < h1` — `BG[i] = analog.Data[i]`, `S2G[i] = σ²_a`;
  `h > h2` — `BG[i] = k·photon.Data[i]`, `S2G[i] = k²·σ²_photon[i]`.

### Added

- **Автосинтез канала дисперсии `S2G`** при склейке. Значения `S2G[i]` —
  дисперсия (σ²) соответствующего бина склеенного сигнала.
- **`LicelProfile.IsS2G() bool`** — предикат для канала дисперсии склейки
  (по аналогии с `IsS2C`/`IsS2A`).
- **`LicelPack.Glue`**: синтезированный `S2G` добавляется/заменяется
  парно с `BG` для каждого `(wavelength, polarization)`. Число профилей
  в каждом файле увеличивается на 2 (BG + S2G).

### Tests

- Переписаны `TestLicelFile_Glue_Success`, `TestLicelPack_Glue_Success`,
  `TestLicelPack_Glue_MultipleFiles`, `TestLicelPack_Glue_ReplacesExisting`
  под оптимальную склейку и возвращаемую пару BG+S2G.
- Добавлены `TestLicelFile_Glue_ReturnsS2G` и
  `TestLicelFile_Glue_S2G_ZeroVarianceGuards` (защита от `0/0`).

## [v2.8.0] — 2026-12-31

### Added

- **Синтетические каналы дисперсии при чтении `.licel`**: `LoadLicelFile` теперь
  автоматически дописывает парные каналы дисперсии (σ²) для каждого исходного
  фотонного (`BC`) и аналогового (`BT`) канала, у которого нет пары.
  - `S2C` соответствует `BC`: `Data[i] = N_i · scaleFactor(BC)`,
    где `N_i = max(0, BC.Data[i] / scaleFactor(BC))` — оценка числа
    отсчётов в бине. Для пуассоновского счёта σ² = N_i.
  - `S2A` соответствует `BT`: `Data[i] = σ²_sample · (1 + 1/M_eff)`,
    где `σ²_sample = Σ(x − mean)² / M_eff` по последним
    `M_eff = min(S2A_WINDOW=400, len(BT.Data))` точкам BT-канала.
    Значение одинаково для всех бинов.
  - Совпадение определяется ключом
    `(DeviceID ∈ {S2C, S2A}, Wavelength, Polarization, NCrate)`;
    уже существующие S2C/S2A не заменяются и не дублируются.
  - Метаданные синтетических каналов (`Active`, `LaserType`, `HighVoltage`,
    `BinWidth`, `Wavelength`, `Polarization`, `BinShift`, `DecBinShift`,
    `AdcBits`, `NShots`, `DiscrLevel`, `NCrate`) копируются из исходного
    канала, чтобы сохранить единицы измерения.
  - `LicelFile.NDatasets` пересчитывается под новое число профилей после
    добавления синтетических пар.
- **`LicelProfile.IsS2C()` / `IsS2A()`** — предикаты для новых каналов
  дисперсии (по аналогии с `IsPhoton`/`IsAnalog`/`IsGlued`).
- **Формат метаданных**: поле `DeviceID` теперь занимает 3 символа вместо 2,
  чтобы вмещать `S2C`/`S2A`. Парсер совместим со старыми 2-символьными ID
  (`BC`, `BT`, `BG`): последняя цифра поля всегда интерпретируется как
  `NCrate`.

### Tests

- `TestLoadLicelFile_AddsS2CForPhotonChannel`,
  `TestLoadLicelFile_AddsS2AForAnalogChannel`,
  `TestLoadLicelFile_LeavesExistingVariancesAlone`,
  `TestLoadLicelFile_NoPhotonOrAnalog_NoVarianceChannels`,
  `TestLoadLicelFile_S2CValuesMatchCounts`,
  `TestLoadLicelFile_S2AValuesMatchVariance`,
  `TestLicelFile_Save_RoundtripWithErrorEstimates`.

## [v2.7.0] — 2026-12-31

### Changed

- **NetCDF3 backend**: `licelformat` now uses
  [`github.com/physicist2018/netcdf3-go`](https://github.com/physicist2018/netcdf3-go)
  instead of `github.com/batchatco/go-native-netcdf`. The public API
  of `SaveToNetCDF3` and `LoadLicelPackFromNetCDF3` is unchanged; the
  on-disk format remains NetCDF-3 Classic (CDF-1).
- **`go.mod`**: Go version bumped to 1.27.5 (required by netcdf3-go).
- **License**: project relicensed to **GPL-3.0-or-later** (SPDX:
  `GPL-3.0-or-later`) to match the new dependency.

### Fixed

- **`NewLicelPackFromZip`**: silently skip dotfile entries (`.DS_Store`,
  `._*` AppleDouble metadata) that some tools bundle into zip archives
  next to legitimate Licel files. Without this, loading the whole pack
  could fail on the first such entry.

## [v2.6.0] — 2026-06-11

### Changed

- **`SaveToNetCDF3`**: полностью переписана схема хранения. Формат — NetCDF3 (Classic/64-bit).
  - Размерности: `file`, `profile`, `range` (вместо `nfiles`, `nprofiles`, `ndata`).
  - Время: float64 Unix timestamp (вместо строк RFC3339).
  - Сигнал: 2D `signal(profile × range)` с NaN-заполнением (вместо плоского `profile_data` с `data_offset`/`data_count`).
  - Добавлена координатная переменная `range` (метры).
- **`LoadLicelPackFromNetCDF3`**: адаптирована под новую схему. Время восстанавливается через `time.Unix`.

### Added

- **Атрибуты переменных** (CF-1.8):
  - Глобальные: `Conventions = CF-1.8`, `source = licelformat v1`, `licelformat_version = 1`.
  - Все float-переменные: `FillValue = NaN`, `long_name`, `units`.
  - Все int-переменные: `FillValue = -1`, `long_name`.
  - `start_time`/`stop_time`: `calendar = standard`.
  - `is_photon`: `flag_values = 0, 1`, `flag_meanings = analog photon_counting`.
  - `signal`: `cell_methods = range: mean`.
- **Тесты**: обновлены под новую схему (изменён тест пустого пакета на ожидание ошибки).

---

## [v2.5.0] — 2026-06-10

### Added

- **`LicelPack.SaveToNetCDF3(fname string) error`** — сохраняет `LicelPack` в NetCDF3 (CDF) файл. Глобальные атрибуты: `start_time`, `stop_time` (ISO 8601). Размерности: `nfiles`, `nprofiles`, `ndata`. File-level переменные: `filename`, `measurement_site`, `measurement_start/stop_time`, `altitude`, `longitude`, `latitude`, `zenith`, `laser1/2/3_nshots/freq`, `ndatasets`. Profile-level переменные: `file_index`, `active`, `photon`, `laser_type`, `n_data_points`, `reserved_0/1/2`, `high_voltage`, `bin_width`, `wavelength`, `polarization`, `bin_shift`, `dec_bin_shift`, `adc_bits`, `n_shots`, `discr_level`, `device_id`, `n_crate`, `data_offset`, `data_count`. Данные профилей — плоский `profile_data` (float64).
- **`LoadLicelPackFromNetCDF3(fname string) (*LicelPack, error)`** — загружает `LicelPack` из NetCDF3 (CDF) файла.
- **Зависимость**: `github.com/batchatco/go-native-netcdf` (чистая Go реализация NetCDF4, используется CDF-режим).
- **Тесты**: `TestLicelPack_SaveToNetCDF3_Roundtrip` (полный roundtrip 2 файлов с профилями), `TestLicelPack_SaveToNetCDF3_Empty` (пустой пак), `TestLicelPack_SaveToNetCDF3_FileWithGluedProfile` (BG-профиль).

### Changed

- **`LicelFile.Glue`**: параметр `polarization string` восстановлен. Сигнатура: `(wvl float64, h1, h2 float64, polarization string) (LicelProfile, error)`. Передайте `""`, чтобы подходила любая поляризация.
- **`LicelPack.Glue`**: параметр `polarization string` восстановлен. Сигнатура: `(wvl float64, h1, h2 float64, polarization string) error`.

---

## [v2.4.3] — 2026-06-04

### Changed

- **`LicelFile.Glue`**: удалён параметр `polarization string`. Метод теперь принимает только `(wvl float64, h1, h2 float64)`. Поиск аналогового и фотонного каналов ведётся по любой поляризации.
- **`LicelPack.Glue`**: удалён параметр `polarization string`. Сигнатура — `(wvl float64, h1, h2 float64) error`.
- **README**: обновлены сигнатуры и примеры вызова `Glue`.

---

## [v2.4.1] — 2026-06-04

### Changed

- **`LicelPack.Glue`**: теперь ищет существующий склеенный профиль (`DeviceID="BG"`) для той же длины волны и поляризации и заменяет его, а не добавляет новый.
- **`SelectProfile`**: теперь пропускает BG-профили (`IsGlued()`) и использует `IsPhoton()`/`IsAnalog()` вместо поля `Photon`.

### Fixed

- **Тесты `SelectProfile`/`Glue`**: добавлен `DeviceID` во все тестовые профили ("BT", "BC") после перехода на `IsPhoton()`/`IsAnalog()`/`IsGlued()`.

### Added

- **`TestLicelPack_Glue_ReplacesExisting`** — тест, проверяющий, что повторный вызов `Glue` заменяет, а не дублирует BG-профиль.

---

## [v2.4.0] — 2026-06-04

### Added

- **`LicelProfile.IsPhoton() bool`** — возвращает `true`, если `DeviceID == "BC"` (фотонный канал).
- **`LicelProfile.IsAnalog() bool`** — возвращает `true`, если `DeviceID == "BT"` (аналоговый канал).
- **`LicelProfile.IsGlued() bool`** — возвращает `true`, если `DeviceID == "BG"` (склеенный канал).
- **Тесты**: 6 тестов `TestLicelProfile_IsPhoton_*`, `TestLicelProfile_IsAnalog_*`, `TestLicelProfile_IsGlued_*`.

---

## [v2.3.0] — 2026-06-04

### Added

- **`LicelFile.Glue(wvl float64, polarization string, h1, h2 float64) (LicelProfile, error)`** — склейка аналогового и цифрового каналов для заданной длины волны и поляризации. В диапазоне высот [h1; h2] вычисляется среднее отношение analog/photon (коэффициент k). Результирующий профиль имеет DeviceID="BG": для h < h1 — данные аналогового канала; для h1 ≤ h ≤ h2 — 0.5*(analog + k*photon); для h > h2 — k*photon.
- **`LicelPack.Glue(wvl float64, polarization string, h1, h2 float64) error`** — вызывает `LicelFile.Glue` для каждого файла в паке и добавляет склеенный профиль в его `Profiles`. При ошибке в любом файле возвращает её с указанием имени файла.
- **Тесты**: 11 тестов (7 для `LicelFile.Glue_*` + 4 для `LicelPack.Glue_*`).

---

## [v2.2.0] — 2026-06-04

### Added

- **`LicelPack.ToProfilesList() LicelProfilesList`** — возвращает все профили из всех файлов пакета в виде одного плоского списка. Исходный пак не изменяется.
- **Тесты**: `TestLicelPack_ToProfilesList_*` (3 шт.).

---

## [v2.1.7] — 2026-06-03

### Added

- **`LicelPack.Filter(cond func(lf *LicelFile) bool) LicelPack`** — возвращает новый пак, содержащий только файлы, удовлетворяющие условию `cond`. Исходный пак не изменяется, `StartTime`/`StopTime` пересчитываются.
- **`LicelPack.FilterProfiles(cond func(pr *LicelProfile) bool) LicelPack`** — возвращает новый пак с отфильтрованными профилями внутри каждого файла. Файлы без подходящих профилей исключаются, `NDatasets` обновляется. Унифицирует `SelectProfile`/`SelectProfiles` под единый интерфейс.
- **`LicelPack.FilterProfilesList(cond func(pr *LicelProfile) bool) LicelProfilesList`** — возвращает объединённый список профилей из всех файлов пакета, удовлетворяющих условию `cond`. Исходный пак не изменяется.
- **Тесты**: `TestLicelPack_Filter_*` (4 шт.), `TestLicelPack_FilterProfiles_*` (4 шт.), `TestLicelPack_FilterProfilesList_*` (4 шт.).

---

## [v2.1.4] — 2026-05-30

### Added

- **`LicelProfile.SetMaxDist(alt float64) error`** — обрезает `Data` и обновляет `NDataPoints` по заданной дальности (`idx = alt / BinWidth`). Ошибка если `idx ≤ 0` или `idx > NDataPoints`.
- **`LicelFile.SetMaxDist(alt float64) error`** — вызывает `SetMaxDist` для каждого профиля в файле.
- **`LicelPack.SetMaxDist(alt float64) error`** — вызывает `SetMaxDist` для каждого файла в паке.
- **Тесты**: `TestLicelProfile_SetMaxDist`, `TestLicelProfile_SetMaxDist_ZeroAlt`, `TestLicelProfile_SetMaxDist_TooLarge`, `TestLicelProfile_SetMaxDist_ZeroBinWidth`, `TestLicelFile_SetMaxDist`, `TestLicelFile_SetMaxDist_Error`, `TestLicelPack_SetMaxDist`, `TestLicelPack_SetMaxDist_Error`.

---

## [v2.1.3] — 2026-05-30

### Added

- **`LicelPack.StopTime`** — поле `time.Time` с bson-тегом `stop_time`. Хранит время окончания последнего измерения в паке.

### Fixed

- **`NewLicelPack`** и **`NewLicelPackFromZip`**: `StartTime` теперь корректно вычисляется как минимальное время начала среди всех загруженных файлов (а не время первого). `StopTime` — максимальное время окончания.

### Changed

- **`go.mod`**: module path изменён на `github.com/physicist2018/licelfile/v2` (соответствует major version v2).
- **`AGENTS.md`**: архитектурный документ переработан — заменена гексагональная архитектура на Clean Architecture с Gin; добавлены принципы инверсии зависимостей, изоляции бизнес-логики, тестируемости; детализирован workflow добавления фич.

---

## [v2.1.2] — 2026-05-30

### Removed

- **`LicelProfile.Profile()`** — мёртвый метод, дублировал логику `float64toInt32Bytes` без учёта масштабирования. Используйте `ProfileRaw()` для получения бинарных данных с правильным unscaling.
- **Тесты `TestLicelProfile_Profile` и `TestLicelProfile_Profile_Empty`** — удалены вместе с методом.

---

## [v2.1.1] — 2026-05-25

### Changed

- **`SelectProfile(isPhoton, wavelength, polarization)`** — добавлен параметр `polarization string`. Передайте `""` чтобы подходила любая поляризация.
- **`SelectProfiles(isPhoton, wavelength, polarization)`** — аналогично, добавлен параметр `polarization string`.

### Added

- Тесты поляризации: `TestLicelFile_SelectProfile` (match by pol, mismatch, any), `TestSelectProfiles` (2 files, multiple polarizations).

---

## [v2.1.0] — 2026-05-25

### Added

- **`LicelPack.ZipCompressionLevel`** — поле для управления степенью сжатия zip-архива (0 = deflate по умолчанию, 1–9 = степень deflate).
- **`writeCompressedEntry`** — вспомогательная функция для создания zip-записей с заданным уровнем сжатия через `CreateRaw`.
- Тест **`TestLicelPack_SaveToZip_CompressionLevels`** — проверяет round-trip для уровней 0, 1, 5, 9.

### Changed

- **`SaveToZip`**: использует `writeCompressedEntry` при `ZipCompressionLevel > 0`, иначе стандартный `zw.Create`.

---

## [v2.0.2] — 2026-05-25

### Changed

- **`parseTime`**: `time.UTC` → `time.Local` — времена теперь парсятся и форматируются в локальном часовом поясе.
- **`FormatSecondLine`**: `.UTC().Format()` → `.Local().Format()` — консистентно с `parseTime`.
- **`isValidFilename`**: regex `^b.*\..+` → `^[a-z].*\..+` — файлы Licel теперь могут начинаться на любую букву `[a-z]`.

### Fixed

- **Тест `TestParseTime`**: убран вызов `.UTC()`, проверяется локальное время напрямую.
- **Тест `TestIsValidFilename`**: `a12345.678901` теперь валидный.

---

## [v2.0.1] — 2026-05-25

### Removed

- **`timefmt` dependency** — парсинг дат переведён на стандартный `time.ParseInLocation`.
- **`zerolog` dependency** — полностью удалена из `go.mod` (не использовалась после v2.0.0).

### Changed

- **`parseTime`**: `timefmt.Strptime` → `time.ParseInLocation("02/01/2006 15:04:05", s, time.UTC)`.
- **`FormatSecondLine`**: `.Format()` → `.UTC().Format()` для консистентности.

### Added

- Тест `TestParseTime_WrongOrder` — проверка, что MM/DD/YYYY не сработает вместо DD/MM/YYYY.

---

## [v2.0.0] — 2026-05-25

### Breaking changes

- **`LoadLicelFile`** — returns `(LicelFile, error)` instead of `LicelFile`.
- **`LoadLicelFileFromReader`** — returns `(LicelFile, error)` instead of `LicelFile`; unused `size` parameter removed.
- **`NewLicelPack`** — returns `(*LicelPack, error)` instead of `*LicelPack`.
- **`NewLicelPackFromZip`** — returns `(*LicelPack, error)` instead of `*LicelPack`.
- **`NewLicelProfile`** — returns `(LicelProfile, error)` instead of `LicelProfile`.
- **`SelectCertainWavelength1`** — renamed to **`SelectProfile`**, returns `(LicelProfile, bool)` instead of `LicelProfile`.
- **`SelectCertainWavelength2`** — renamed to **`SelectProfiles`**, operates on `*LicelPack` value receiver.
- **`LicelProfile.Profile()`** — returns `([]byte, error)` instead of `string`.
- **`LicelProfilesList`** — moved from `licelfile.go` to `licelprofile.go` (same package, no import change).

### Removed

- **zerolog** dependency removed from the library. Errors are returned to the caller instead of calling `log.Fatal()`.
- `SelectCertainWavelength1`, `SelectCertainWavelength2` — replaced by `SelectProfile` / `SelectProfiles`.

### Fixed

- **round-trip save/load**: `Save()` previously wrote already-scaled data, causing double-scaling on reload. Fixed via `ProfileRaw()` method.
- **`Save()` filename bug**: no longer appends `"1"` to the filename.
- **`Metadata()` reserved fields**: `Reserved[1]` and `Reserved[2]` are now serialized instead of hardcoded `0, 0`.
- **`str2Bool`, `str2Int`, `str2Float`**: no longer silently swallow parse errors; all return `error`.
- **`readAndTrimLine`, `skipCRLF`, `parseTime`**: no longer call `log.Fatal()`; errors are returned.

### Added

- **`LicelFile.WriteTo(w io.Writer, fname string) error`** — serialize directly into any `io.Writer`.
- **`LicelProfile.scaleFactor() float64`** — computes the channel's scale factor.
- **`LicelProfile.ProfileRaw() ([]byte, error)`** — returns unscaled binary data (for safe save/reload round-trips).
- **`LicelPack.SaveToZip(zipPath string) error`** — saves all pack files into a zip archive.
- **30 unit tests** across `licelfile_test.go`, `licelprofile_test.go`, `licelpack_test.go`.
- **Validation**: `NewLicelProfile` checks field count, `wavelength.polarization` format, and wraps all parse errors.

### Changed

- **`Save()`** uses `bufio.Writer` and delegates to `WriteTo()`.
- **`loadFromReader`** eliminates ~80% code duplication between `LoadLicelFile` and `LoadLicelFileFromReader`.
- **`isValidFilename`** uses a pre-compiled `regexp` instead of compiling on each call.
