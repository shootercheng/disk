package scan

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/shootercheng/disk/v3/internal/scan"
	"github.com/shootercheng/disk/v3/internal/usage"
)

// BenchmarkScan compares the same synthetic directory tree in serial and
// parallel modes. The fixture is built before timing, and the high reporting
// threshold keeps terminal output from dominating the measurements.
func BenchmarkScan(b *testing.B) {
	const fileSize = 256
	for _, count := range []int{64, 1024} {
		b.Run(fmt.Sprintf("files_%d", count), func(b *testing.B) {
			root := b.TempDir()
			payload := make([]byte, fileSize)
			for i := range count {
				dir := filepath.Join(root, fmt.Sprintf("group_%02d", i/64), fmt.Sprintf("dir_%02d", i/8%8))
				if err := os.MkdirAll(dir, 0755); err != nil {
					b.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("file_%04d", i)), payload, 0644); err != nil {
					b.Fatal(err)
				}
			}

			expected := int64(count * fileSize)
			for _, workers := range []int{1, 2, 4} {
				name := "serial"
				if workers > 1 {
					name = fmt.Sprintf("parallel_%d", workers)
				}
				b.Run(name, func(b *testing.B) {
					b.ReportAllocs()
					for b.Loop() {
						scanner := scan.NewScanner(math.MaxInt64, nil, &usage.LogicalUsage{})
						var total int64
						if workers == 1 {
							total = scanner.ScanInputPath(root)
						} else {
							total = scan.NewParallelScanner(workers, scanner).Scan(root).GetSize()
						}
						if total != expected {
							b.Fatalf("scan size = %d; want %d", total, expected)
						}
					}
				})
			}
		})
	}
}
