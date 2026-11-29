package recognition

import "math"

// fft is an in-place iterative radix-2 FFT. It is a direct port of the
// Flutter app's beat_analysis.fft, so the spectral landmarks produced by the
// two applications are identical for the same PCM.
func fft(re, im []float64) {
	n := len(re)
	if n < 2 || n&(n-1) != 0 {
		return
	}
	for i, j := 1, 0; i < n; i++ {
		bit := n >> 1
		for j&bit != 0 {
			j ^= bit
			bit >>= 1
		}
		j ^= bit
		if i < j {
			re[i], re[j] = re[j], re[i]
			im[i], im[j] = im[j], im[i]
		}
	}
	for length := 2; length <= n; length <<= 1 {
		angle := -2 * math.Pi / float64(length)
		wLenRe, wLenIm := math.Cos(angle), math.Sin(angle)
		half := length / 2
		for i := 0; i < n; i += length {
			wRe, wIm := 1.0, 0.0
			for k := 0; k < half; k++ {
				uRe, uIm := re[i+k], im[i+k]
				vRe := re[i+k+half]*wRe - im[i+k+half]*wIm
				vIm := re[i+k+half]*wIm + im[i+k+half]*wRe
				re[i+k], im[i+k] = uRe+vRe, uIm+vIm
				re[i+k+half], im[i+k+half] = uRe-vRe, uIm-vIm
				nextRe := wRe*wLenRe - wIm*wLenIm
				wIm = wRe*wLenIm + wIm*wLenRe
				wRe = nextRe
			}
		}
	}
}
