// SPDX-License-Identifier: BSD-3-Clause

package domain

import (
	"math"
	"sort"
)

const (
	// ReferenceCurveVersion identifies the embedded WHO Child Growth Standards
	// (2006), WHO Growth Reference (2007), CDC/NHANES adult plateau, and
	// Baltimore Longitudinal Study of Aging (Sorkin et al. 1999) Cole LMS
	// stature parameterization evaluated by this calculator.
	ReferenceCurveVersion = "who-cdc-blsa-lms-v1"

	// Standard normal quantiles for clinical 5th and 95th percentile reference
	// bounds (Phi^{-1}(0.05) and Phi^{-1}(0.95)).
	zScoreP05 = -1.6448536269514722
	zScoreP95 = 1.6448536269514722

	minPercentileDisplay = 0.1
	maxPercentileDisplay = 99.9

	// Reference age at which skeletal epiphyseal fusion completes and peak
	// adult plateau stature is evaluated.
	adultPeakAgeYears = 20.0

	// Age marking the transition from peak adult stature plateau into gradual
	// intervertebral and postural late-life decline.
	adultDeclineStartAgeYears = 40.0

	femalePubertalSpurtStartYears = 9.5
	femalePubertalSpurtEndYears   = 14.0
	malePubertalSpurtStartYears   = 11.5
	malePubertalSpurtEndYears     = 16.0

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

// Read-only sex-specific Cole LMS stature curves and early-childhood genetic
// canalization curve initialized once at package startup via Fritsch-Carlson
// monotone piecewise cubic Hermite interpolation (PCHIP), ensuring C^1
// continuity, zero overshoot on the adult plateau, and thread-safe reads.
var (
	maleHeightCurve   = newLMSCurve(maleHeightKnots)
	femaleHeightCurve = newLMSCurve(femaleHeightKnots)
	canalizationCurve = newScalarCurve(
		[]float64{0.0, 0.5, 1.0, 2.0, 3.5, 5.0, 6.0},
		[]float64{0.45, 0.60, 0.72, 0.86, 0.96, 1.00, 1.00},
	)
)

// maleHeightKnots encodes sex-specific Cole LMS stature anchors (L = 1.0
// Gaussian height-for-age) calibrated to WHO 2006 (0–5 yr), WHO 2007 (5–19 yr),
// CDC/NHANES adult plateau (20–40 yr), and BLSA late-life decline (40–115 yr).
var maleHeightKnots = []lmsKnot{
	{ageYears: 0.00, l: 1.0, m: 49.9, s: 0.0380},
	{ageYears: 0.25, l: 1.0, m: 61.4, s: 0.0355},
	{ageYears: 0.50, l: 1.0, m: 67.6, s: 0.0345},
	{ageYears: 1.00, l: 1.0, m: 75.7, s: 0.0345},
	{ageYears: 1.50, l: 1.0, m: 82.3, s: 0.0355},
	{ageYears: 2.00, l: 1.0, m: 87.8, s: 0.0365},
	{ageYears: 3.00, l: 1.0, m: 96.1, s: 0.0385},
	{ageYears: 4.00, l: 1.0, m: 103.3, s: 0.0405},
	{ageYears: 5.00, l: 1.0, m: 110.0, s: 0.0418},
	{ageYears: 6.00, l: 1.0, m: 116.0, s: 0.0428},
	{ageYears: 7.00, l: 1.0, m: 121.7, s: 0.0438},
	{ageYears: 8.00, l: 1.0, m: 127.3, s: 0.0445},
	{ageYears: 9.00, l: 1.0, m: 132.6, s: 0.0452},
	{ageYears: 10.0, l: 1.0, m: 137.8, s: 0.0460},
	{ageYears: 11.0, l: 1.0, m: 143.1, s: 0.0468},
	{ageYears: 12.0, l: 1.0, m: 149.1, s: 0.0475},
	{ageYears: 13.0, l: 1.0, m: 156.5, s: 0.0480},
	{ageYears: 14.0, l: 1.0, m: 165.0, s: 0.0465},
	{ageYears: 15.0, l: 1.0, m: 171.2, s: 0.0440},
	{ageYears: 16.0, l: 1.0, m: 174.4, s: 0.0420},
	{ageYears: 17.0, l: 1.0, m: 175.8, s: 0.0410},
	{ageYears: 18.0, l: 1.0, m: 176.4, s: 0.0405},
	{ageYears: 19.0, l: 1.0, m: 176.7, s: 0.0402},
	{ageYears: 20.0, l: 1.0, m: 176.8, s: 0.0400},
	{ageYears: 25.0, l: 1.0, m: 176.8, s: 0.0400},
	{ageYears: 30.0, l: 1.0, m: 176.8, s: 0.0400},
	{ageYears: 40.0, l: 1.0, m: 176.8, s: 0.0400},
	{ageYears: 50.0, l: 1.0, m: 176.2, s: 0.0402},
	{ageYears: 60.0, l: 1.0, m: 175.3, s: 0.0405},
	{ageYears: 70.0, l: 1.0, m: 174.0, s: 0.0410},
	{ageYears: 80.0, l: 1.0, m: 172.3, s: 0.0415},
	{ageYears: 90.0, l: 1.0, m: 170.4, s: 0.0420},
	{ageYears: 100.0, l: 1.0, m: 168.8, s: 0.0425},
	{ageYears: 115.0, l: 1.0, m: 167.3, s: 0.0430},
}

// femaleHeightKnots encodes sex-specific Cole LMS stature anchors reflecting
// earlier female pubertal takeoff/PHV (~11–12 yr) and greater post-menopausal
// vertebral stature decline (~5–8 cm by 80–90 yr; Sorkin et al. 1999).
var femaleHeightKnots = []lmsKnot{
	{ageYears: 0.00, l: 1.0, m: 49.1, s: 0.0378},
	{ageYears: 0.25, l: 1.0, m: 59.8, s: 0.0355},
	{ageYears: 0.50, l: 1.0, m: 65.7, s: 0.0350},
	{ageYears: 1.00, l: 1.0, m: 74.0, s: 0.0350},
	{ageYears: 1.50, l: 1.0, m: 80.7, s: 0.0360},
	{ageYears: 2.00, l: 1.0, m: 86.4, s: 0.0370},
	{ageYears: 3.00, l: 1.0, m: 95.1, s: 0.0390},
	{ageYears: 4.00, l: 1.0, m: 102.7, s: 0.0410},
	{ageYears: 5.00, l: 1.0, m: 109.4, s: 0.0422},
	{ageYears: 6.00, l: 1.0, m: 115.1, s: 0.0432},
	{ageYears: 7.00, l: 1.0, m: 120.8, s: 0.0442},
	{ageYears: 8.00, l: 1.0, m: 126.6, s: 0.0450},
	{ageYears: 9.00, l: 1.0, m: 132.2, s: 0.0455},
	{ageYears: 10.0, l: 1.0, m: 138.4, s: 0.0460},
	{ageYears: 11.0, l: 1.0, m: 145.6, s: 0.0465},
	{ageYears: 12.0, l: 1.0, m: 153.2, s: 0.0450},
	{ageYears: 13.0, l: 1.0, m: 158.2, s: 0.0430},
	{ageYears: 14.0, l: 1.0, m: 160.8, s: 0.0415},
	{ageYears: 15.0, l: 1.0, m: 162.1, s: 0.0405},
	{ageYears: 16.0, l: 1.0, m: 162.8, s: 0.0400},
	{ageYears: 17.0, l: 1.0, m: 163.1, s: 0.0398},
	{ageYears: 18.0, l: 1.0, m: 163.3, s: 0.0398},
	{ageYears: 19.0, l: 1.0, m: 163.4, s: 0.0398},
	{ageYears: 20.0, l: 1.0, m: 163.5, s: 0.0398},
	{ageYears: 25.0, l: 1.0, m: 163.5, s: 0.0398},
	{ageYears: 30.0, l: 1.0, m: 163.5, s: 0.0398},
	{ageYears: 40.0, l: 1.0, m: 163.5, s: 0.0398},
	{ageYears: 50.0, l: 1.0, m: 162.8, s: 0.0402},
	{ageYears: 60.0, l: 1.0, m: 161.7, s: 0.0408},
	{ageYears: 70.0, l: 1.0, m: 160.0, s: 0.0415},
	{ageYears: 80.0, l: 1.0, m: 157.8, s: 0.0422},
	{ageYears: 90.0, l: 1.0, m: 155.4, s: 0.0430},
	{ageYears: 100.0, l: 1.0, m: 153.4, s: 0.0435},
	{ageYears: 115.0, l: 1.0, m: 151.6, s: 0.0440},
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

// buildPCHIPSlopes computes Fritsch-Carlson / Fritsch-Butland monotone
// piecewise cubic Hermite tangents so flat plateaus have exact zero slope and
// rapid growth transitions remain strictly shape-preserving without overshoot.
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

func evalHermite(x, x0, x1, y0, y1, m0, m1 float64) (val, deriv float64) {
	h := x1 - x0
	t := (x - x0) / h
	t2 := t * t
	t3 := t2 * t

	val = (2*t3-3*t2+1)*y0 + (t3-2*t2+t)*h*m0 + (-2*t3+3*t2)*y1 + (t3-t2)*h*m1
	deriv = ((6*t2-6*t)*y0 + (3*t2-4*t+1)*h*m0 + (-6*t2+6*t)*y1 + (3*t2-2*t)*h*m1) / h
	return val, deriv
}

func (c scalarCurve) eval(x float64) (val, deriv float64) {
	n := len(c.xs)
	if x <= c.xs[0] {
		return c.ys[0], c.slopes[0]
	}
	if x >= c.xs[n-1] {
		return c.ys[n-1], 0
	}
	idx := sort.Search(n, func(i int) bool { return c.xs[i] > x }) - 1
	return evalHermite(x, c.xs[idx], c.xs[idx+1], c.ys[idx], c.ys[idx+1], c.slopes[idx], c.slopes[idx+1])
}

type lmsPoint struct {
	l      float64
	m      float64
	mPrime float64
	s      float64
	sPrime float64
}

func curveForGender(g Gender) lmsCurve {
	if g == GenderFemale {
		return femaleHeightCurve
	}
	return maleHeightCurve
}

func (c lmsCurve) eval(ageYears float64) lmsPoint {
	n := len(c.knots)
	if ageYears <= c.knots[0].ageYears {
		k := c.knots[0]
		return lmsPoint{
			l:      k.l,
			m:      k.m,
			mPrime: c.mSlopes[0],
			s:      k.s,
			sPrime: c.sSlopes[0],
		}
	}
	if ageYears >= c.knots[n-1].ageYears {
		k := c.knots[n-1]
		return lmsPoint{
			l:      k.l,
			m:      k.m,
			mPrime: 0,
			s:      k.s,
			sPrime: 0,
		}
	}
	idx := sort.Search(n, func(i int) bool { return c.knots[i].ageYears > ageYears }) - 1
	k0 := c.knots[idx]
	k1 := c.knots[idx+1]

	mVal, mPrime := evalHermite(ageYears, k0.ageYears, k1.ageYears, k0.m, k1.m, c.mSlopes[idx], c.mSlopes[idx+1])
	sVal, sPrime := evalHermite(ageYears, k0.ageYears, k1.ageYears, k0.s, k1.s, c.sSlopes[idx], c.sSlopes[idx+1])
	frac := (ageYears - k0.ageYears) / (k1.ageYears - k0.ageYears)
	lVal := k0.l + frac*(k1.l-k0.l)

	return lmsPoint{
		l:      lVal,
		m:      mVal,
		mPrime: mPrime,
		s:      sVal,
		sPrime: sPrime,
	}
}

// lmsHeightFromZ evaluates Cole's Box-Cox LMS inverse transformation y(Z).
func lmsHeightFromZ(pt lmsPoint, z float64) float64 {
	if math.Abs(pt.l) < 1e-9 {
		return pt.m * math.Exp(pt.s*z)
	}
	base := max(lmsBaseFloor, 1.0+pt.l*pt.s*z)
	return pt.m * math.Pow(base, 1.0/pt.l)
}

// lmsZFromHeight evaluates Cole's Box-Cox LMS standard-deviation score Z(y).
func lmsZFromHeight(pt lmsPoint, heightCM float64) float64 {
	if math.Abs(pt.l) < 1e-9 {
		return math.Log(heightCM/pt.m) / pt.s
	}
	return (math.Pow(heightCM/pt.m, pt.l) - 1.0) / (pt.l * pt.s)
}

// lmsVelocity evaluates the analytic time derivative dH/dt (cm/year) along an
// LMS trajectory with Z(t) and Z'(t).
func lmsVelocity(pt lmsPoint, z, zPrime float64) float64 {
	szPrime := pt.sPrime*z + pt.s*zPrime
	if math.Abs(pt.l) < 1e-9 {
		expTerm := math.Exp(pt.s * z)
		return pt.mPrime*expTerm + pt.m*expTerm*szPrime
	}
	base := max(lmsBaseFloor, 1.0+pt.l*pt.s*z)
	uPow := math.Pow(base, 1.0/pt.l)
	return pt.mPrime*uPow + pt.m*(uPow/base)*szPrime
}

// percentileFromZ converts a standard normal Z-score to a clinical percentile
// clamped within [0.1, 99.9].
func percentileFromZ(z float64) float64 {
	pct := 50.0 * (1.0 + math.Erf(z/math.Sqrt2))
	return min(max(pct, minPercentileDisplay), maxPercentileDisplay)
}
