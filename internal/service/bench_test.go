package service

import "testing"

func BenchmarkGenerateCode(b *testing.B) {
	for b.Loop() {
		_, err := generateCode(6)
		if err != nil {
			b.Fatal(err)
		}
	}
}
