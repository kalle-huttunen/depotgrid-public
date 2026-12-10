package chunker

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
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

// LocalChunkLocation points to a FastCDC byte span on disk so CLI tools avoid buffering full builds in RAM.
type LocalChunkLocation struct {
	ChunkSHA256       string
	CompressedSHA256  string
	UncompressedBytes int64
	CompressedBytes   int64
	FilePath          string
	OffsetBytes       int64
}

// DirectoryIndexResult contains file manifests and lightweight on-disk chunk offsets.
type DirectoryIndexResult struct {
	Files          []FileManifest
	ChunkLocations map[string]LocalChunkLocation
	TotalBytes     int64
}

// IndexDirectoryChunks streams files in bounded windows, recording FastCDC metadata and disk locations without retaining chunk bytes in RAM.
func IndexDirectoryChunks(rootDir string) (*DirectoryIndexResult, error) {
	relPaths, err := sortedRegularFiles(rootDir)
	if err != nil {
		return nil, err
	}
	enc, err := zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedDefault))
	if err != nil {
		return nil, fmt.Errorf("init zstd encoder: %w", err)
	}
	defer func() { _ = enc.Close() }()

	res := &DirectoryIndexResult{
		ChunkLocations: make(map[string]LocalChunkLocation),
	}
	window := make([]byte, MaxChunkSize*2)
	var compScratch []byte

	for _, rel := range relPaths {
		full := filepath.Join(rootDir, filepath.FromSlash(rel))
		f, openErr := os.Open(full)
		if openErr != nil {
			return nil, openErr
		}
		info, statErr := f.Stat()
		if statErr != nil {
			_ = f.Close()
			return nil, statErr
		}

		fileHasher := sha256.New()
		fm := FileManifest{
			RelativePath: rel,
			SizeBytes:    info.Size(),
			Mode:         uint32(info.Mode().Perm()),
		}

		if info.Size() == 0 {
			comp := enc.EncodeAll(nil, compScratch[:0])
			rawHash := sha256Hex(nil)
			compHash := sha256Hex(comp)
			fm.FileSHA256 = rawHash
			fm.Chunks = append(fm.Chunks, ChunkRef{
				ChunkSHA256:       rawHash,
				CompressedSHA256:  compHash,
				OffsetBytes:       0,
				UncompressedBytes: 0,
				CompressedBytes:   int64(len(comp)),
			})
			if _, ok := res.ChunkLocations[rawHash]; !ok {
				res.ChunkLocations[rawHash] = LocalChunkLocation{
					ChunkSHA256:      rawHash,
					CompressedSHA256: compHash,
					CompressedBytes:  int64(len(comp)),
					FilePath:         full,
				}
			}
		} else {
			filled := 0
			var fileOffset int64
			eof := false
			for !eof || filled > 0 {
				for !eof && filled < MaxChunkSize {
					n, rErr := f.Read(window[filled:])
					if n > 0 {
						_, _ = fileHasher.Write(window[filled : filled+n])
						filled += n
					}
					if errors.Is(rErr, io.EOF) {
						eof = true
						break
					}
					if rErr != nil {
						_ = f.Close()
						return nil, rErr
					}
				}
				if filled == 0 {
					break
				}
				cut := nextFastCDCCut(window[:filled])
				piece := window[:cut]
				compScratch = enc.EncodeAll(piece, compScratch[:0])
				rawHash := sha256Hex(piece)
				compHash := sha256Hex(compScratch)
				compLen := int64(len(compScratch))

				fm.Chunks = append(fm.Chunks, ChunkRef{
					ChunkSHA256:       rawHash,
					CompressedSHA256:  compHash,
					OffsetBytes:       fileOffset,
					UncompressedBytes: int64(cut),
					CompressedBytes:   compLen,
				})
				if _, ok := res.ChunkLocations[rawHash]; !ok {
					res.ChunkLocations[rawHash] = LocalChunkLocation{
						ChunkSHA256:       rawHash,
						CompressedSHA256:  compHash,
						UncompressedBytes: int64(cut),
						CompressedBytes:   compLen,
						FilePath:          full,
						OffsetBytes:       fileOffset,
					}
				}
				copy(window, window[cut:filled])
				filled -= cut
				fileOffset += int64(cut)
			}
			fm.FileSHA256 = hex.EncodeToString(fileHasher.Sum(nil))
		}
		_ = f.Close()
		res.Files = append(res.Files, fm)
		res.TotalBytes += info.Size()
	}
	return res, nil
}

// ReadRawChunk reads and verifies a single uncompressed chunk from its indexed disk location.
func ReadRawChunk(loc LocalChunkLocation) ([]byte, error) {
	if loc.UncompressedBytes == 0 {
		return nil, nil
	}
	f, err := os.Open(loc.FilePath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()

	buf := make([]byte, loc.UncompressedBytes)
	if _, err := io.ReadFull(io.NewSectionReader(f, loc.OffsetBytes, loc.UncompressedBytes), buf); err != nil {
		return nil, err
	}
	if got := sha256Hex(buf); got != loc.ChunkSHA256 {
		return nil, fmt.Errorf("local chunk %s mutated on disk (got %s)", loc.ChunkSHA256, got)
	}
	return buf, nil
}

// ReadAndCompressChunk reads one chunk from disk on demand and returns its Zstd-compressed bytes.
func ReadAndCompressChunk(loc LocalChunkLocation) ([]byte, error) {
	raw, err := ReadRawChunk(loc)
	if err != nil {
		return nil, err
	}
	enc, err := zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedDefault))
	if err != nil {
		return nil, err
	}
	defer func() { _ = enc.Close() }()

	comp := enc.EncodeAll(raw, nil)
	if loc.CompressedSHA256 != "" && sha256Hex(comp) != loc.CompressedSHA256 {
		return nil, fmt.Errorf("compressed chunk sha256 drift for %s", loc.ChunkSHA256)
	}
	return comp, nil
}

func sortedRegularFiles(rootDir string) ([]string, error) {
	var relPaths []string
	err := filepath.WalkDir(rootDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() || !d.Type().IsRegular() {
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
	return relPaths, nil
}

// SliceDirectory walks rootDir deterministically and produces FastCDC chunks for every regular file.
func SliceDirectory(rootDir string) (*DirectorySliceResult, error) {
	relPaths, err := sortedRegularFiles(rootDir)
	if err != nil {
		return nil, err
	}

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
