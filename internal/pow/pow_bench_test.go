package pow

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"testing"
	"time"
)

var powBenchDifficulties = []int{8, 12, 14, 16}

func solveBounded(challenge string, bits, maxIters int) (solution string, hashes int, ok bool) {
	var raw [4]byte
	var hexBuf [8]byte
	payload := make([]byte, len(challenge)+len(hexBuf))
	copy(payload, challenge)
	prefixLen := len(challenge)

	for i := 0; i < maxIters; i++ {
		raw[0] = byte(i >> 24)
		raw[1] = byte(i >> 16)
		raw[2] = byte(i >> 8)
		raw[3] = byte(i)
		hex.Encode(hexBuf[:], raw[:])
		copy(payload[prefixLen:], hexBuf[:])

		sum := sha256.Sum256(payload)
		if leadingZeroBits(sum[:]) >= bits {
			return string(hexBuf[:]), i + 1, true
		}
	}
	return "", maxIters, false
}

func TestPoWBoundedSolveAndVerify(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	for _, bits := range powBenchDifficulties {
		t.Run(fmt.Sprintf("%dbits", bits), func(t *testing.T) {
			challenge := Challenge{
				Nonce:      fmt.Sprintf("test-pow-nonce-%d", bits),
				Purpose:    PurposeRegistration,
				Difficulty: bits,
				ExpiresAt:  now.Add(5 * time.Minute),
			}
			solution, hashes, ok := solveBounded(challenge.Nonce, bits, 1<<20)
			if !ok {
				t.Fatalf("failed to solve %d-bit challenge within bound", bits)
			}
			if hashes < 1 {
				t.Fatalf("invalid hash count %d", hashes)
			}
			proof := Proof{Nonce: challenge.Nonce, Solution: solution}
			if err := Verify(challenge, proof, PurposeRegistration, "", now); err != nil {
				t.Fatalf("Verify failed: %v", err)
			}
		})
	}
}

func BenchmarkPoWVerify(b *testing.B) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	for _, bits := range powBenchDifficulties {
		b.Run(fmt.Sprintf("%dbits", bits), func(b *testing.B) {
			challenge := Challenge{
				Nonce:      fmt.Sprintf("bench-verify-nonce-%d", bits),
				Purpose:    PurposeRegistration,
				Difficulty: bits,
				ExpiresAt:  now.Add(5 * time.Minute),
			}
			solution, _, ok := solveBounded(challenge.Nonce, bits, 1<<20)
			if !ok {
				b.Fatalf("failed to prepare %d-bit solution", bits)
			}
			proof := Proof{Nonce: challenge.Nonce, Solution: solution}

			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if err := Verify(challenge, proof, PurposeRegistration, "", now); err != nil {
					b.Fatalf("Verify failed: %v", err)
				}
			}
		})
	}
}

func BenchmarkPoWSolve(b *testing.B) {
	const seedCount = 16
	const maxIters = 1 << 20
	nonces := make([]string, seedCount)
	for i := range nonces {
		nonces[i] = fmt.Sprintf("bench-solve-seed-%02d", i)
	}

	for _, bits := range powBenchDifficulties {
		b.Run(fmt.Sprintf("%dbits", bits), func(b *testing.B) {
			var totalHashes int64
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				nonce := nonces[i%seedCount]
				_, hashes, ok := solveBounded(nonce, bits, maxIters)
				if !ok {
					b.Fatalf("solveBounded exceeded %d iterations for %d bits (nonce=%s)", maxIters, bits, nonce)
				}
				totalHashes += int64(hashes)
			}
			b.ReportMetric(float64(totalHashes)/float64(b.N), "hashes/op")
		})
	}
}
