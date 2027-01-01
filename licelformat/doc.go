// Package licelformat читает и пишет файлы лидара Licel в исходном
// текстовом формате, а также в виде NetCDF3 (CF-1.8).
//
// # Структуры
//
//   - LicelFile — единичное измерение: метаданные плюс список профилей
//     (LicelProfilesList / []LicelProfile).
//   - LicelProfile — один измерительный канал (DeviceID ∈ {"BC","BT","BG",...}).
//   - LicelPack — коллекция LicelFile, ключ — имя файла.
//
// # Каналы и σ²-каналы
//
// Сигнальные каналы:
//
//   - "BC" — фотонный счёт (Photon=true), единицы совпадают с Data исходного BT
//     благодаря встроенному scale-фактору.
//   - "BT" — аналоговый сигнал (Photon=false), единицы = милливольты.
//   - "BG" — склейка BC+BT (метод (LicelFile).Glue и (LicelPack).Average).
//
// Для каждого сигнального канала автоматически синтезируется парный σ²-канал.
// Единицы измерения σ² совпадают с исходным сигналом (σ² лежит в scaled-шкале
// сигнала, а не в «натуральной» σ² = N*scale²).
//
// Имена σ²-каналов:
//
//   - "S2C" — от BC: σ² фотоотсчётов в scaled-шкале BC. Для каждого бина i:
//
// ```text
// scale  = BC.scaleFactor()
// N_i    = max(0, BC.Data[i] / scale)
// S2C[i] = N_i * scale
// ```
//
// σ² как «истинная Пуассоновская дисперсия» = N_i * scale², но в канал пишется
// n*scale, чтобы единицы совпадали с BC.Data.
//
//   - "S2A" — от BT: глобальная σ² аналогового канала, одинакова по бинам.
//     Оценка по последним M = min(S2A_WINDOW, len(Data)) точкам:
//
// ```text
// tail    = BT.Data[n-M : n]
// mean    = mean(tail)
// σ²      = ( Σ (x - mean)² / M ) * (1 + 1/M)
// S2A[i]  = σ²    (одинаково для всех бинов)
// ```
//
//   - "S2G" — от BG: оптимальная σ² склеенного канала (Кунингам, обратная
//     дисперсия). На каждый бин:
//
// ```text
// N_i        = max(0, BC.Data[i] / photonScale)
// σ²_phot    = N_i * photonScale²
// σ²_analog  = analogVarianceGlobal(BT.Data)
// k          = mean_i (BT.Data[i] / BC.Data[i])   // оценка по всему файлу
// σ²_b       = k² * σ²_phot
// S2G[i]     = (σ²_analog * σ²_b) / (σ²_analog + σ²_b)    если знаменатель > 0
// S2G[i]     = 0                                          иначе
// ```
//
// S2G строится только если в группе есть и BC, и BT.
//
// При загрузке одного LicelFile синтез σ² делает addErrorEstimateProfiles
// (только S2C и S2A). S2G появляется там, где есть склейка: в методе
// (LicelFile).Glue и в (LicelPack).Average.
//
// # Усреднение по обратной дисперсии
//
// (LicelPack).Average(dt1, dt2, opts...) оптимально (по обратной σ²)
// усредняет файлы пака в один LicelFile:
//
// ```text
// avg[i] = Σ (w_k * x_k[i]) / Σ w_k
// σ²_avg = 1 / Σ w_k
// w_k    = 1 / σ²_k
// ```
//
// Стратегии выбора σ²_k (AverageOption.WithStrategy):
//
//   - AverageStrategyRecompute (по умолчанию): σ² для весов всегда
//     пересчитывается из модельных формул (photon / analog). Входные
//     S2C/S2A/S2G игнорируются.
//   - AverageStrategyPropagate: σ² берётся из парного S2C/S2A/S2G входа,
//     если он есть; иначе fallback в Recompute.
//
// # NetCDF3 (CF-1.8)
//
// (LicelPack).SaveToNetCDF3(fname) пишет данные в формате CF-1.8: 2D-сигнал
// (profile × range) с NaN-паддингом, измерения file / profile / range /
// string_length, координата range с единицами meters, переменные сигнала
// с FillValue=NaN и cell_methods="range: mean".
package licelformat
