// SPDX-License-Identifier: BSD-3-Clause

package domain

import (
	"math"
	"sort"
)

const (
	// ReferenceCurveVersion identifies the embedded WHO Child Growth Standards
	// (2006), WHO Growth Reference (2007) / CDC pediatric curves, CDC/NHANES
	// adult reference baselines, and IOM 2009 (Rasmussen & Yaktine) gestational
	// weight-gain and recovery parameterization evaluated by this calculator.
	ReferenceCurveVersion = "who-cdc-iom-weight-lms-v1"

	// Standard normal quantiles for clinical 5th and 95th percentile reference
	// bounds (Phi^{-1}(0.05) and Phi^{-1}(0.95)).
	zScoreP05 = -1.6448536269514722
	zScoreP95 = 1.6448536269514722

	minPercentileDisplay = 0.1
	maxPercentileDisplay = 99.9

	// Healthy adult WHO BMI band (kg/m^2) used for height-calibrated adult
	// clinical reference weight intervals when stature is available.
	adultHealthyBMIMin = 18.5
	adultHealthyBMIMax = 24.9

	// IOM 2009 pre-pregnancy BMI category thresholds (kg/m^2).
	iomUnderweightMaxBMI = 18.5
	iomNormalMaxBMI      = 25.0
	iomOverweightMaxBMI  = 30.0

	// Postpartum and post-loss physiological involution constants.
	// Acute delivery sheds fetus, placenta, and amniotic fluid (~45% of peak
	// gestational gain); residual maternal fluid/tissue mass (~55%) resolves
	// smoothly across [resolved_at_sim, recovery_end_sim].
	postpartumRetainedFraction = 0.55
	postLossRetainedFraction   = 0.45
	recoveryInvolutionExponent = 1.5

	maxGestationWeeksClamp = 42.0
	trimester1MaxWeeks     = 13.0
	trimester2MaxWeeks     = 27.0

	lmsBaseFloor = 0.2
)

type lmsKnot struct {
	ageYears float64
	l        float64
	m        float64
	s        float64
}

type lmsCurve struct {
	knots   []lmsKnot
	mSlopes []float64
	sSlopes []float64
}

type scalarCurve struct {
	xs     []float64
	ys     []float64
	slopes []float64
}

type lmsPoint struct {
	l float64
	m float64
	s float64
}

type gainTarget struct {
	minKG float64
	midKG float64
	maxKG float64
}

// Read-only sex-specific Cole LMS weight-for-age curves, adult median height
// anchors (aligned with attr-height for height-calibrated adult reference
// baselines), and IOM 2009 gestational gain progression spline initialized once
// at package startup via Fritsch-Carlson monotone piecewise cubic Hermite
// interpolation (PCHIP) for C^1 smoothness and thread-safe reads.
var (
	maleWeightCurve   = newLMSCurve(maleWeightKnots)
	femaleWeightCurve = newLMSCurve(femaleWeightKnots)

	maleAdultRefHeightCurve = newScalarCurve(
		[]float64{18.0, 20.0, 40.0, 50.0, 60.0, 70.0, 80.0, 90.0, 100.0, 115.0},
		[]float64{176.4, 176.8, 176.8, 176.2, 175.3, 174.0, 172.3, 170.4, 168.8, 167.3},
	)
	femaleAdultRefHeightCurve = newScalarCurve(
		[]float64{18.0, 20.0, 40.0, 50.0, 60.0, 70.0, 80.0, 90.0, 100.0, 115.0},
		[]float64{163.3, 163.5, 163.5, 162.8, 161.7, 160.0, 157.8, 155.4, 153.4, 151.6},
	)

	// Cumulative fraction of 40-week term IOM gestational weight gain across
	// gestational age in weeks (0-4 wk negligible embryonic phase, 13 wk ~12%
	// first-trimester accrual, 27 wk ~55% second-trimester accrual, 40 wk 100%
	// term target, 42 wk gentle post-term plateau).
	gestationalProgressCurve = newScalarCurve(
		[]float64{0.0, 4.0, 8.0, 13.0, 20.0, 27.0, 34.0, 40.0, 42.0},
		[]float64{0.00, 0.01, 0.05, 0.12, 0.32, 0.55, 0.80, 1.00, 1.02},
	)
)

// maleWeightKnots encodes sex-specific Cole Box-Cox LMS body-mass anchors
// calibrated to WHO 2006 (0-5 yr), WHO 2007 / CDC (5-19 yr), CDC/NHANES adult
// healthy baselines (20-65 yr), and gradual late-life sarcopenic mass shifts
// (65-115 yr). Negative L in childhood/adulthood models the right-skewed human
// body-mass distribution.
var maleWeightKnots = []lmsKnot{
	{ageYears: 0.00, l: 0.3487, m: 3.35, s: 0.1460},
	{ageYears: 0.25, l: 0.1738, m: 6.37, s: 0.1173},
	{ageYears: 0.50, l: 0.1150, m: 7.93, s: 0.1112},
	{ageYears: 1.00, l: 0.0500, m: 9.65, s: 0.1086},
	{ageYears: 1.50, l: 0.0100, m: 10.94, s: 0.1080},
	{ageYears: 2.00, l: -0.0400, m: 12.15, s: 0.1095},
	{ageYears: 3.00, l: -0.1200, m: 14.34, s: 0.1145},
	{ageYears: 4.00, l: -0.2000, m: 16.35, s: 0.1195},
	{ageYears: 5.00, l: -0.2800, m: 18.34, s: 0.1245},
	{ageYears: 6.00, l: -0.3500, m: 20.51, s: 0.1300},
	{ageYears: 7.00, l: -0.4200, m: 22.90, s: 0.1365},
	{ageYears: 8.00, l: -0.4800, m: 25.43, s: 0.1430},
	{ageYears: 9.00, l: -0.5200, m: 28.13, s: 0.1495},
	{ageYears: 10.0, l: -0.5500, m: 31.16, s: 0.1550},
	{ageYears: 11.0, l: -0.5700, m: 34.60, s: 0.1590},
	{ageYears: 12.0, l: -0.5800, m: 38.80, s: 0.1610},
	{ageYears: 13.0, l: -0.5800, m: 44.20, s: 0.1600},
	{ageYears: 14.0, l: -0.5600, m: 50.80, s: 0.1560},
	{ageYears: 15.0, l: -0.5300, m: 57.20, s: 0.1510},
	{ageYears: 16.0, l: -0.5000, m: 62.10, s: 0.1470},
	{ageYears: 17.0, l: -0.4800, m: 65.50, s: 0.1440},
	{ageYears: 18.0, l: -0.4600, m: 67.80, s: 0.1420},
	{ageYears: 19.0, l: -0.4500, m: 69.50, s: 0.1410},
	{ageYears: 20.0, l: -0.4500, m: 70.60, s: 0.1400},
	{ageYears: 30.0, l: -0.4500, m: 72.50, s: 0.1420},
	{ageYears: 40.0, l: -0.4500, m: 73.20, s: 0.1450},
	{ageYears: 50.0, l: -0.4500, m: 73.00, s: 0.1460},
	{ageYears: 60.0, l: -0.4500, m: 72.00, s: 0.1460},
	{ageYears: 70.0, l: -0.4200, m: 69.80, s: 0.1450},
	{ageYears: 80.0, l: -0.3800, m: 66.80, s: 0.1440},
	{ageYears: 90.0, l: -0.3500, m: 63.80, s: 0.1440},
	{ageYears: 100.0, l: -0.3200, m: 61.40, s: 0.1440},
	{ageYears: 115.0, l: -0.3000, m: 59.20, s: 0.1440},
}

// femaleWeightKnots encodes sex-specific Cole Box-Cox LMS body-mass anchors
// reflecting earlier female pubertal growth acceleration, healthy non-pregnant
// adult baselines (20-65 yr), and gradual late-life sarcopenic mass shifts.
var femaleWeightKnots = []lmsKnot{
	{ageYears: 0.00, l: 0.3809, m: 3.23, s: 0.1417},
	{ageYears: 0.25, l: 0.1600, m: 5.85, s: 0.1219},
	{ageYears: 0.50, l: 0.0800, m: 7.30, s: 0.1180},
	{ageYears: 1.00, l: 0.0000, m: 8.95, s: 0.1160},
	{ageYears: 1.50, l: -0.0600, m: 10.23, s: 0.1165},
	{ageYears: 2.00, l: -0.1100, m: 11.48, s: 0.1185},
	{ageYears: 3.00, l: -0.1900, m: 13.85, s: 0.1235},
	{ageYears: 4.00, l: -0.2700, m: 16.07, s: 0.1290},
	{ageYears: 5.00, l: -0.3400, m: 18.22, s: 0.1345},
	{ageYears: 6.00, l: -0.4000, m: 20.21, s: 0.1400},
	{ageYears: 7.00, l: -0.4500, m: 22.40, s: 0.1455},
	{ageYears: 8.00, l: -0.4900, m: 25.00, s: 0.1510},
	{ageYears: 9.00, l: -0.5200, m: 28.20, s: 0.1560},
	{ageYears: 10.0, l: -0.5400, m: 31.90, s: 0.1595},
	{ageYears: 11.0, l: -0.5500, m: 36.30, s: 0.1610},
	{ageYears: 12.0, l: -0.5400, m: 41.50, s: 0.1590},
	{ageYears: 13.0, l: -0.5200, m: 46.10, s: 0.1540},
	{ageYears: 14.0, l: -0.5000, m: 49.80, s: 0.1490},
	{ageYears: 15.0, l: -0.4800, m: 52.40, s: 0.1450},
	{ageYears: 16.0, l: -0.4700, m: 54.20, s: 0.1430},
	{ageYears: 17.0, l: -0.4600, m: 55.50, s: 0.1420},
	{ageYears: 18.0, l: -0.4500, m: 56.60, s: 0.1410},
	{ageYears: 19.0, l: -0.4500, m: 57.50, s: 0.1405},
	{ageYears: 20.0, l: -0.4500, m: 58.40, s: 0.1400},
	{ageYears: 30.0, l: -0.4500, m: 60.00, s: 0.1420},
	{ageYears: 40.0, l: -0.4500, m: 60.80, s: 0.1450},
	{ageYears: 50.0, l: -0.4500, m: 60.80, s: 0.1460},
	{ageYears: 60.0, l: -0.4500, m: 59.80, s: 0.1460},
	{ageYears: 70.0, l: -0.4200, m: 57.80, s: 0.1450},
	{ageYears: 80.0, l: -0.3800, m: 55.00, s: 0.1440},
	{ageYears: 90.0, l: -0.3500, m: 52.20, s: 0.1440},
	{ageYears: 100.0, l: -0.3200, m: 50.00, s: 0.1440},
	{ageYears: 115.0, l: -0.3000, m: 48.20, s: 0.1440},
}

func newLMSCurve(knots []lmsKnot) lmsCurve {
	xs := make([]float64, len(knots))
	ms := make([]float64, len(knots))
	ss := make([]float64, len(knots))
	for i, k := range knots {
		xs[i] = k.ageYears
		ms[i] = k.m
		ss[i] = k.s
	}
	return lmsCurve{
		knots:   knots,
		mSlopes: buildPCHIPSlopes(xs, ms),
		sSlopes: buildPCHIPSlopes(xs, ss),
	}
}

func newScalarCurve(xs, ys []float64) scalarCurve {
	return scalarCurve{
		xs:     xs,
		ys:     ys,
		slopes: buildPCHIPSlopes(xs, ys),
	}
}

// buildPCHIPSlopes computes Fritsch-Carlson monotone piecewise cubic Hermite
// tangents so flat plateaus maintain exact zero slope and growth/gestational
// curves remain strictly shape-preserving without overshoot.
func buildPCHIPSlopes(xs, ys []float64) []float64 {
	n := len(xs)
	slopes := make([]float64, n)
	if n < 2 {
		return slopes
	}

	h := make([]float64, n-1)
	delta := make([]float64, n-1)
	for i := range n - 1 {
		h[i] = xs[i+1] - xs[i]
		delta[i] = (ys[i+1] - ys[i]) / h[i]
	}

	if n == 2 {
		slopes[0] = delta[0]
		slopes[1] = delta[0]
		return slopes
	}

	for i := 1; i < n-1; i++ {
		if delta[i-1]*delta[i] <= 0 {
			slopes[i] = 0
			continue
		}
		w1 := 2*h[i] + h[i-1]
		w2 := h[i] + 2*h[i-1]
		slopes[i] = (w1 + w2) / (w1/delta[i-1] + w2/delta[i])
	}

	d0 := ((2*h[0]+h[1])*delta[0] - h[0]*delta[1]) / (h[0] + h[1])
	slopes[0] = clampEndpointSlope(d0, delta[0])

	dn := ((2*h[n-2]+h[n-3])*delta[n-2] - h[n-2]*delta[n-3]) / (h[n-2] + h[n-3])
	slopes[n-1] = clampEndpointSlope(dn, delta[n-2])

	return slopes
}

func clampEndpointSlope(d, deltaAdj float64) float64 {
	if deltaAdj == 0 || d*deltaAdj <= 0 {
		return 0
	}
	if math.Abs(d) > 3*math.Abs(deltaAdj) {
		return 3 * deltaAdj
	}
	return d
}

func evalHermite(x, x0, x1, y0, y1, m0, m1 float64) float64 {
	h := x1 - x0
	t := (x - x0) / h
	t2 := t * t
	t3 := t2 * t
	return (2*t3-3*t2+1)*y0 + (t3-2*t2+t)*h*m0 + (-2*t3+3*t2)*y1 + (t3-t2)*h*m1
}

func (c scalarCurve) eval(x float64) float64 {
	n := len(c.xs)
	if x <= c.xs[0] {
		return c.ys[0]
	}
	if x >= c.xs[n-1] {
		return c.ys[n-1]
	}
	idx := sort.Search(n, func(i int) bool { return c.xs[i] > x }) - 1
	return evalHermite(x, c.xs[idx], c.xs[idx+1], c.ys[idx], c.ys[idx+1], c.slopes[idx], c.slopes[idx+1])
}

func weightCurveForGender(g Gender) lmsCurve {
	if g == GenderFemale {
		return femaleWeightCurve
	}
	return maleWeightCurve
}

func adultRefHeightCM(g Gender, ageYears float64) float64 {
	if g == GenderFemale {
		return femaleAdultRefHeightCurve.eval(ageYears)
	}
	return maleAdultRefHeightCurve.eval(ageYears)
}

func (c lmsCurve) eval(ageYears float64) lmsPoint {
	n := len(c.knots)
	if ageYears <= c.knots[0].ageYears {
		k := c.knots[0]
		return lmsPoint{l: k.l, m: k.m, s: k.s}
	}
	if ageYears >= c.knots[n-1].ageYears {
		k := c.knots[n-1]
		return lmsPoint{l: k.l, m: k.m, s: k.s}
	}
	idx := sort.Search(n, func(i int) bool { return c.knots[i].ageYears > ageYears }) - 1
	k0 := c.knots[idx]
	k1 := c.knots[idx+1]

	mVal := evalHermite(ageYears, k0.ageYears, k1.ageYears, k0.m, k1.m, c.mSlopes[idx], c.mSlopes[idx+1])
	sVal := evalHermite(ageYears, k0.ageYears, k1.ageYears, k0.s, k1.s, c.sSlopes[idx], c.sSlopes[idx+1])
	frac := (ageYears - k0.ageYears) / (k1.ageYears - k0.ageYears)
	lVal := k0.l + frac*(k1.l-k0.l)

	return lmsPoint{l: lVal, m: mVal, s: sVal}
}

// lmsWeightFromZ evaluates Cole's Box-Cox LMS inverse transformation y(Z).
func lmsWeightFromZ(pt lmsPoint, z float64) float64 {
	if math.Abs(pt.l) < 1e-9 {
		return pt.m * math.Exp(pt.s*z)
	}
	base := max(lmsBaseFloor, 1.0+pt.l*pt.s*z)
	return pt.m * math.Pow(base, 1.0/pt.l)
}

// lmsZFromWeight evaluates Cole's Box-Cox LMS standard-deviation score Z(y).
func lmsZFromWeight(pt lmsPoint, weightKG float64) float64 {
	if math.Abs(pt.l) < 1e-9 {
		return math.Log(weightKG/pt.m) / pt.s
	}
	return (math.Pow(weightKG/pt.m, pt.l) - 1.0) / (pt.l * pt.s)
}

// percentileFromZ converts a standard normal Z-score to a clinical percentile
// clamped within [0.1, 99.9].
func percentileFromZ(z float64) float64 {
	pct := 50.0 * (1.0 + math.Erf(z/math.Sqrt2))
	return min(max(pct, minPercentileDisplay), maxPercentileDisplay)
}

// iomTermGainTarget returns the 40-week IOM 2009 / Rasmussen & Yaktine
// gestational weight-gain target (min, midpoint, max kg) stratified by
// pre-pregnancy BMI and singleton versus multiple gestation.
func iomTermGainTarget(prePregnancyBMI float64, isMultiple bool) gainTarget {
	if isMultiple {
		switch {
		case prePregnancyBMI > 0 && prePregnancyBMI < iomUnderweightMaxBMI:
			return gainTarget{minKG: 18.0, midKG: 21.5, maxKG: 26.0}
		case prePregnancyBMI >= iomOverweightMaxBMI:
			return gainTarget{minKG: 11.3, midKG: 14.5, maxKG: 19.1}
		case prePregnancyBMI >= iomNormalMaxBMI:
			return gainTarget{minKG: 14.1, midKG: 17.5, maxKG: 22.7}
		default:
			return gainTarget{minKG: 16.8, midKG: 19.5, maxKG: 24.5}
		}
	}

	switch {
	case prePregnancyBMI > 0 && prePregnancyBMI < iomUnderweightMaxBMI:
		return gainTarget{minKG: 12.5, midKG: 15.0, maxKG: 18.0}
	case prePregnancyBMI >= iomOverweightMaxBMI:
		return gainTarget{minKG: 5.0, midKG: 7.0, maxKG: 9.0}
	case prePregnancyBMI >= iomNormalMaxBMI:
		return gainTarget{minKG: 7.0, midKG: 9.5, maxKG: 11.5}
	default:
		return gainTarget{minKG: 11.5, midKG: 13.5, maxKG: 16.0}
	}
}

// evalGestationalGainAtWeek returns the expected (min, midpoint, max) maternal
// gestational mass gain in kg at the given gestational week.
func evalGestationalGainAtWeek(weeks float64, prePregnancyBMI float64, isMultiple bool) gainTarget {
	clampedWeeks := min(max(weeks, 0.0), maxGestationWeeksClamp)
	frac := gestationalProgressCurve.eval(clampedWeeks)
	term := iomTermGainTarget(prePregnancyBMI, isMultiple)
	return gainTarget{
		minKG: term.minKG * frac,
		midKG: term.midKG * frac,
		maxKG: term.maxKG * frac,
	}
}

// evalRecoveryResidualFraction computes the remaining physiological fraction
// of retained postpartum or post-loss mass across progress in [0, 1].
func evalRecoveryResidualFraction(progress float64, isLiveBirth bool) float64 {
	p := min(max(progress, 0.0), 1.0)
	if p >= 1.0 {
		return 0.0
	}
	retained := postLossRetainedFraction
	if isLiveBirth {
		retained = postpartumRetainedFraction
	}
	return retained * math.Pow(1.0-p, recoveryInvolutionExponent)
}

func muscleConditionTrajectoryFactor(mc MuscleCondition, ageYears float64) float64 {
	if ageYears < 15.0 {
		return 1.0
	}
	switch mc {
	case MuscleConditionWeak:
		return 0.93
	case MuscleConditionSporty:
		return 1.04
	case MuscleConditionBodyBuilder:
		return 1.14
	default:
		return 1.0
	}
}
