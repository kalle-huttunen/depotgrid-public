package chunker

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"

	"github.com/klauspost/compress/zstd"
)

const (
	MinChunkSize = 256 * 1024
	AvgChunkSize = 1024 * 1024
	MaxChunkSize = 4 * 1024 * 1024

	// FastCDC normalized two-level bitmasks centered around 1 MiB (2^20):
	// 19 bits before AvgChunkSize, 21 bits after AvgChunkSize.
	maskSmall = uint64((1 << 21) - 1)
	maskLarge = uint64((1 << 19) - 1)
)

var gearTable = buildDeterministicGearTable()

func buildDeterministicGearTable() [256]uint64 {
	var tbl [256]uint64
	for i := 0; i < 256; i++ {
		seed := [5]byte{'F', 'C', 'D', 'C', byte(i)}
		sum := sha256.Sum256(seed[:])
		tbl[i] = binary.LittleEndian.Uint64(sum[:8])
	}
	return tbl
}

// SlicedChunk holds one content-defined chunk and its Zstd-compressed payload.
type SlicedChunk struct {
	ChunkSHA256       string
	CompressedSHA256  string
	OffsetBytes       int64
	UncompressedBytes int64
	CompressedBytes   int64
	CompressedData    []byte
}

// nextFastCDCCut returns the length of the next content-defined chunk in buf.
func nextFastCDCCut(buf []byte) int {
	n := len(buf)
	if n <= MinChunkSize {
		return n
	}
	if n > MaxChunkSize {
		n = MaxChunkSize
	}

	center := AvgChunkSize
	if center > n {
		center = n
	}

	var fp uint64
	i := MinChunkSize
	for ; i < center; i++ {
		fp = (fp << 1) + gearTable[buf[i]]
		if (fp & maskSmall) == 0 {
			return i
		}
	}
	for ; i < n; i++ {
		fp = (fp << 1) + gearTable[buf[i]]
		if (fp & maskLarge) == 0 {
			return i
		}
	}
	return n
}

// SliceAndCompress splits raw bytes via FastCDC and compresses each chunk with Zstd.
func SliceAndCompress(data []byte) ([]SlicedChunk, error) {
	enc, err := zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedDefault))
	if err != nil {
		return nil, fmt.Errorf("init zstd encoder: %w", err)
	}
	defer func() { _ = enc.Close() }()

	if len(data) == 0 {
		comp := enc.EncodeAll(nil, nil)
		rawHash := sha256Hex(nil)
		compHash := sha256Hex(comp)
		return []SlicedChunk{{
			ChunkSHA256:       rawHash,
			CompressedSHA256:  compHash,
			OffsetBytes:       0,
			UncompressedBytes: 0,
			CompressedBytes:   int64(len(comp)),
			CompressedData:    comp,
		}}, nil
	}

	var chunks []SlicedChunk
	var offset int64
	rem := data
	for len(rem) > 0 {
		cut := nextFastCDCCut(rem)
		piece := rem[:cut]
		comp := enc.EncodeAll(piece, make([]byte, 0, len(piece)/2))
		chunks = append(chunks, SlicedChunk{
			ChunkSHA256:       sha256Hex(piece),
			CompressedSHA256:  sha256Hex(comp),
			OffsetBytes:       offset,
			UncompressedBytes: int64(len(piece)),
			CompressedBytes:   int64(len(comp)),
			CompressedData:    comp,
		})
		offset += int64(cut)
		rem = rem[cut:]
	}
	return chunks, nil
}

// DecompressAndVerify decompresses Zstd bytes and checks both compressed and raw SHA-256 digests.
func DecompressAndVerify(compData []byte, expectedCompSHA, expectedRawSHA string) ([]byte, error) {
	if expectedCompSHA != "" && sha256Hex(compData) != expectedCompSHA {
		return nil, fmt.Errorf("compressed chunk sha256 mismatch: expected %s", expectedCompSHA)
	}
	dec, err := zstd.NewReader(nil)
	if err != nil {
		return nil, fmt.Errorf("init zstd decoder: %w", err)
	}
	defer dec.Close()

	raw, err := dec.DecodeAll(compData, nil)
	if err != nil {
		return nil, fmt.Errorf("decompress chunk: %w", err)
	}
	if got := sha256Hex(raw); got != expectedRawSHA {
		return nil, fmt.Errorf("uncompressed chunk sha256 mismatch: expected %s, got %s", expectedRawSHA, got)
	}
	return raw, nil
}

// DirectorySliceResult contains the manifest entries and unique deduplicated compressed chunks.
type DirectorySliceResult struct {
	Files        []FileManifest
	UniqueChunks map[string]SlicedChunk
	TotalBytes   int64
}

// SliceDirectory walks rootDir deterministically and produces FastCDC chunks for every regular file.
func SliceDirectory(rootDir string) (*DirectorySliceResult, error) {
	var relPaths []string
	err := filepath.WalkDir(rootDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rel, relErr := filepath.Rel(rootDir, path)
		if relErr != nil {
			return relErr
		}
		relPaths = append(relPaths, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(relPaths)

	res := &DirectorySliceResult{
		UniqueChunks: make(map[string]SlicedChunk),
	}

	for _, rel := range relPaths {
		full := filepath.Join(rootDir, filepath.FromSlash(rel))
		info, statErr := os.Stat(full)
		if statErr != nil {
			return nil, statErr
		}
		raw, readErr := os.ReadFile(full)
		if readErr != nil {
			return nil, readErr
		}
		sliced, sliceErr := SliceAndCompress(raw)
		if sliceErr != nil {
			return nil, sliceErr
		}
		fm := FileManifest{
			RelativePath: rel,
			SizeBytes:    int64(len(raw)),
			FileSHA256:   sha256Hex(raw),
			Mode:         uint32(info.Mode().Perm()),
		}
		for _, ch := range sliced {
			fm.Chunks = append(fm.Chunks, ChunkRef{
				ChunkSHA256:       ch.ChunkSHA256,
				CompressedSHA256:  ch.CompressedSHA256,
				OffsetBytes:       ch.OffsetBytes,
				UncompressedBytes: ch.UncompressedBytes,
				CompressedBytes:   ch.CompressedBytes,
			})
			if _, exists := res.UniqueChunks[ch.ChunkSHA256]; !exists {
				res.UniqueChunks[ch.ChunkSHA256] = ch
			}
		}
		res.Files = append(res.Files, fm)
		res.TotalBytes += int64(len(raw))
	}
	return res, nil
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
