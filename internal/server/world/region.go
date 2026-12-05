package world

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/golem-mc/golem/internal/config"
	"github.com/klauspost/compress/zlib"
)

const (
	sectorSize      = 4096
	chunksPerRegion = 32 * 32
	regionHeaderLen = 2 * sectorSize

	compressGzip byte = 1
	compressZlib byte = 2
	compressNone byte = 3
	compressLZ4  byte = 4

	externalFlag byte = 0x80

	externalSectorThreshold = 256
)

var errUnreadable = errors.New("its stored data could not be read, so it is not overwritten")

type saveFormat struct {
	compression byte
	sync        bool
}

var defaultSaveFormat = saveFormat{compression: compressZlib}

func parseSaveFormat(name string, sync bool) (saveFormat, error) {
	format := saveFormat{compression: compressZlib, sync: sync}
	if !slices.Contains(config.RegionFileCompressions, name) {
		return format, fmt.Errorf("not one of %s: %q", strings.Join(config.RegionFileCompressions, ", "), name)
	}
	switch name {
	case "lz4":
		format.compression = compressLZ4
	case "none":
		format.compression = compressNone
	}
	return format, nil
}

// mutex so a save never lands inside a load from the same region.
type regionFile struct {
	path   string
	file   *os.File
	format saveFormat

	mu            sync.Mutex
	offsets       [chunksPerRegion]uint32
	timestamp     [chunksPerRegion]uint32
	used          []bool
	unreadable    [chunksPerRegion]bool
	anyUnreadable bool
	pastEnd       [chunksPerRegion]bool
}

func regionCoords(pos ChunkPos) (int32, int32) {
	return pos.X >> 5, pos.Z >> 5
}

func regionIndex(x, z int32) int {
	return int((x & 31) + (z&31)*32)
}

func regionFilePath(dir string, rx, rz int32) string {
	return filepath.Join(dir, "region", fmt.Sprintf("r.%d.%d.mca", rx, rz))
}

func externalChunkPath(regionPath string, pos ChunkPos) string {
	return filepath.Join(filepath.Dir(regionPath), fmt.Sprintf("c.%d.%d.mcc", pos.X, pos.Z))
}

func openRegion(path string, format saveFormat) (*regionFile, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("create region directory: %w", err)
	}
	return openRegionFile(path, format, true)
}

func peekRegion(path string, format saveFormat) (*regionFile, error) {
	return openRegionFile(path, format, false)
}

func openRegionFile(path string, format saveFormat, create bool) (*regionFile, error) {
	flag := os.O_RDWR
	if create {
		flag |= os.O_CREATE
	}
	file, err := os.OpenFile(path, flag, 0o644)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}

	rf := &regionFile{path: path, file: file, format: format}
	rf.force(0, regionHeaderLen/sectorSize)
	stat, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, fmt.Errorf("stat %s: %w", path, err)
	}
	if stat.Size() < regionHeaderLen {
		if !create {
			file.Close()
			return nil, fmt.Errorf("%s: header truncated to %d bytes", path, stat.Size())
		}
		if err := file.Truncate(regionHeaderLen); err != nil {
			file.Close()
			return nil, fmt.Errorf("init %s: %w", path, err)
		}
		return rf, nil
	}

	header := make([]byte, regionHeaderLen)
	if _, err := file.ReadAt(header, 0); err != nil {
		file.Close()
		return nil, fmt.Errorf("read header of %s: %w", path, err)
	}
	for i := range chunksPerRegion {
		rf.offsets[i] = binary.BigEndian.Uint32(header[i*4:])
		rf.timestamp[i] = binary.BigEndian.Uint32(header[sectorSize+i*4:])
		sector, count := int64(rf.offsets[i]>>8), int(rf.offsets[i]&0xFF)
		if sector*sectorSize > stat.Size() {
			slog.Warn("region file entry points past the end of the file, ignoring it",
				"file", path, "index", i, "sector", sector)
			rf.offsets[i] = 0
			rf.pastEnd[i] = true
			continue
		}
		if sector >= regionHeaderLen/sectorSize {
			rf.force(int(sector), count)
		}
	}
	return rf, nil
}

func (rf *regionFile) force(start, count int) {
	if n := start + count; n > len(rf.used) {
		rf.used = append(rf.used, make([]bool, n-len(rf.used))...)
	}
	for i := start; i < start+count; i++ {
		rf.used[i] = true
	}
}

func (rf *regionFile) free(start, count int) {
	for i := start; i < start+count && i < len(rf.used); i++ {
		rf.used[i] = false
	}
}

func (rf *regionFile) allocate(count int) int {
	start := 0
	for {
		for start < len(rf.used) && rf.used[start] {
			start++
		}
		end := start
		for end < len(rf.used) && !rf.used[end] && end-start < count {
			end++
		}
		if end == len(rf.used) || end-start >= count {
			rf.force(start, count)
			return start
		}
		start = end
	}
}

func (rf *regionFile) readChunk(pos ChunkPos) ([]byte, error) {
	data, err := rf.chunkData(pos, false)
	if err != nil {
		rf.markUnreadable(regionIndex(pos.X, pos.Z))
	}
	return data, err
}

func (rf *regionFile) peekChunk(pos ChunkPos) ([]byte, error) {
	return rf.chunkData(pos, true)
}

func (rf *regionFile) chunkData(pos ChunkPos, peek bool) ([]byte, error) {
	index := regionIndex(pos.X, pos.Z)
	compType, payload, err := rf.readRecord(index, peek)
	if err == nil && payload == nil {
		return nil, nil
	}
	if err == nil {
		var data []byte
		if data, err = rf.decodeRecord(pos, compType, payload); err == nil {
			return data, nil
		}
	}
	return nil, fmt.Errorf("chunk %d in %s: %w", index, rf.path, err)
}

func (rf *regionFile) decodeRecord(pos ChunkPos, compType byte, payload []byte) ([]byte, error) {
	if compType&externalFlag != 0 {
		data, err := os.ReadFile(externalChunkPath(rf.path, pos))
		if err != nil {
			return nil, fmt.Errorf("read its external file: %w", err)
		}
		return decompress(compType&^externalFlag, data)
	}
	return decompress(compType, payload)
}

func (rf *regionFile) markUnreadable(index int) {
	rf.mu.Lock()
	rf.unreadable[index] = true
	rf.anyUnreadable = true
	rf.mu.Unlock()
}

func (rf *regionFile) hasUnreadable() bool {
	rf.mu.Lock()
	defer rf.mu.Unlock()
	return rf.anyUnreadable
}

func (rf *regionFile) readRecord(index int, peek bool) (byte, []byte, error) {
	rf.mu.Lock()
	defer rf.mu.Unlock()

	if peek && rf.pastEnd[index] {
		return 0, nil, errors.New("its offset points past the end of the file")
	}
	offset := rf.offsets[index]
	sector, count := int(offset>>8), int(offset&0xFF)
	if peek && offset != 0 && count == 0 {
		return 0, nil, errors.New("it occupies zero sectors")
	}
	if offset == 0 || count == 0 {
		return 0, nil, nil
	}
	if sector < regionHeaderLen/sectorSize {
		return 0, nil, errors.New("it starts inside the header")
	}

	var head [5]byte
	if _, err := rf.file.ReadAt(head[:], int64(sector)*sectorSize); err != nil {
		return 0, nil, fmt.Errorf("read its header: %w", err)
	}
	length := int64(binary.BigEndian.Uint32(head[:4]))
	if length == 0 {
		return 0, nil, nil
	}
	if length-1 > int64(count)*sectorSize-5 {
		return 0, nil, fmt.Errorf("its length %d overruns its %d sectors", length, count)
	}
	payload := make([]byte, length-1)
	if _, err := rf.file.ReadAt(payload, int64(sector)*sectorSize+5); err != nil {
		return 0, nil, fmt.Errorf("read %d bytes: %w", len(payload), err)
	}
	return head[4], payload, nil
}

func decompress(compType byte, payload []byte) ([]byte, error) {
	var r io.ReadCloser
	var err error
	switch compType {
	case compressZlib:
		zr, _ := zlibReaders.Get().(io.ReadCloser)
		if zr == nil {
			zr, err = zlib.NewReader(bytes.NewReader(payload))
		} else {
			err = zr.(zlib.Resetter).Reset(bytes.NewReader(payload), nil)
		}
		if err != nil {
			if zr != nil {
				zr.Close()
			}
			return nil, fmt.Errorf("decompress: %w", err)
		}
		defer func() {
			zr.Close()
			zlibReaders.Put(zr)
		}()
		out := bytes.NewBuffer(make([]byte, 0, len(payload)*16))
		if _, err := out.ReadFrom(zr); err != nil {
			return nil, fmt.Errorf("decompress: %w", err)
		}
		return out.Bytes(), nil
	case compressGzip:
		r, err = gzip.NewReader(bytes.NewReader(payload))
	case compressNone:
		return payload, nil
	case compressLZ4:
		return lz4DecompressStream(payload)
	default:
		return nil, fmt.Errorf("unknown compression %d", compType)
	}
	if err != nil {
		return nil, fmt.Errorf("decompress: %w", err)
	}
	defer r.Close()
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("decompress: %w", err)
	}
	return data, nil
}

var zlibReaders sync.Pool

var zlibWriters = sync.Pool{New: func() any { w, _ := zlib.NewWriterLevel(nil, 6); return w }}

func compressPayload(compression byte, data []byte) ([]byte, error) {
	switch compression {
	case compressZlib:
		var compressed bytes.Buffer
		writer := zlibWriters.Get().(*zlib.Writer)
		defer zlibWriters.Put(writer)
		writer.Reset(&compressed)
		if _, err := writer.Write(data); err != nil {
			writer.Close()
			return nil, err
		}
		if err := writer.Close(); err != nil {
			return nil, err
		}
		return compressed.Bytes(), nil
	case compressLZ4:
		return lz4CompressStream(data), nil
	case compressNone:
		return data, nil
	}
	return nil, fmt.Errorf("unknown compression %d", compression)
}

func (rf *regionFile) writeChunk(pos ChunkPos, nbtData []byte) error {
	index := regionIndex(pos.X, pos.Z)
	payload, err := compressPayload(rf.format.compression, nbtData)
	if err != nil {
		return fmt.Errorf("compress chunk %d in %s: %w", index, rf.path, err)
	}

	sectors := (5 + len(payload) + sectorSize - 1) / sectorSize
	external := sectors >= externalSectorThreshold
	if external {
		sectors = 1
	}

	rf.mu.Lock()
	defer rf.mu.Unlock()
	if rf.unreadable[index] {
		return fmt.Errorf("chunk %d in %s: %w", index, rf.path, errUnreadable)
	}

	oldExternal, err := rf.chunkExternal(index)
	if err != nil {
		return err
	}
	sector := rf.allocate(sectors)
	old, oldTime := rf.offsets[index], rf.timestamp[index]

	var staged string
	if external {
		if staged, err = rf.stageExternalChunk(pos, payload); err == nil {
			err = rf.writeStub(sector)
		}
	} else {
		padded := make([]byte, sectors*sectorSize)
		binary.BigEndian.PutUint32(padded[:4], uint32(1+len(payload)))
		padded[4] = rf.format.compression
		copy(padded[5:], payload)
		if _, err = rf.file.WriteAt(padded, int64(sector)*sectorSize); err == nil && rf.format.sync {
			err = rf.file.Sync()
		}
	}
	if err != nil {
		if staged != "" {
			os.Remove(staged)
		}
		rf.free(sector, sectors)
		return fmt.Errorf("write chunk %d in %s: %w", index, rf.path, err)
	}

	rf.offsets[index] = uint32(sector<<8 | sectors)
	rf.timestamp[index] = uint32(time.Now().Unix())
	if err := rf.writeHeader(); err != nil {
		if staged != "" {
			os.Remove(staged)
		}
		rf.offsets[index], rf.timestamp[index] = old, oldTime
		rf.free(sector, sectors)
		return err
	}
	rf.pastEnd[index] = false
	if staged != "" {
		if err := os.Rename(staged, externalChunkPath(rf.path, pos)); err != nil {
			return fmt.Errorf("commit chunk %d in %s: %w", index, rf.path, err)
		}
	} else if oldExternal {
		if err := os.Remove(externalChunkPath(rf.path, pos)); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("remove chunk %d in %s's old external file: %w", index, rf.path, err)
		}
	}
	if oldSector := int(old >> 8); old != 0 && oldSector >= regionHeaderLen/sectorSize {
		rf.free(oldSector, int(old&0xFF))
	}
	return nil
}

func (rf *regionFile) removeChunk(pos ChunkPos) error {
	index := regionIndex(pos.X, pos.Z)
	rf.mu.Lock()
	defer rf.mu.Unlock()
	if rf.unreadable[index] {
		return fmt.Errorf("chunk %d in %s: %w", index, rf.path, errUnreadable)
	}
	old := rf.offsets[index]
	if old == 0 {
		rf.pastEnd[index] = false
		return nil
	}
	wasExternal, err := rf.chunkExternal(index)
	if err != nil {
		return err
	}
	oldTime := rf.timestamp[index]
	rf.offsets[index] = 0
	rf.timestamp[index] = uint32(time.Now().Unix())
	if err := rf.writeHeader(); err != nil {
		rf.offsets[index], rf.timestamp[index] = old, oldTime
		return err
	}
	if sector := int(old >> 8); sector >= regionHeaderLen/sectorSize {
		rf.free(sector, int(old&0xFF))
	}
	if wasExternal {
		if err := os.Remove(externalChunkPath(rf.path, pos)); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("remove chunk %d in %s's external file: %w", index, rf.path, err)
		}
	}
	return nil
}

func (rf *regionFile) writeStub(sector int) error {
	var stub [sectorSize]byte
	binary.BigEndian.PutUint32(stub[:4], 1)
	stub[4] = rf.format.compression | externalFlag
	if _, err := rf.file.WriteAt(stub[:], int64(sector)*sectorSize); err != nil {
		return err
	}
	if rf.format.sync {
		return rf.file.Sync()
	}
	return nil
}

func (rf *regionFile) stagedExternalPath(pos ChunkPos) string {
	return filepath.Join(filepath.Dir(rf.path), fmt.Sprintf("tmp-%d-%d.mcc", pos.X, pos.Z))
}

func (rf *regionFile) stageExternalChunk(pos ChunkPos, payload []byte) (string, error) {
	path := rf.stagedExternalPath(pos)
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return "", err
	}
	fail := func(err error) (string, error) {
		file.Close()
		os.Remove(path)
		return "", err
	}
	if _, err := file.Write(payload); err != nil {
		return fail(err)
	}
	if rf.format.sync {
		if err := file.Sync(); err != nil {
			return fail(err)
		}
	}
	if err := file.Close(); err != nil {
		os.Remove(path)
		return "", err
	}
	return path, nil
}

func (rf *regionFile) writeHeader() error {
	header := make([]byte, regionHeaderLen)
	for i := range chunksPerRegion {
		binary.BigEndian.PutUint32(header[i*4:], rf.offsets[i])
		binary.BigEndian.PutUint32(header[sectorSize+i*4:], rf.timestamp[i])
	}
	if _, err := rf.file.WriteAt(header, 0); err != nil {
		return fmt.Errorf("write header of %s: %w", rf.path, err)
	}
	if rf.format.sync {
		if err := rf.file.Sync(); err != nil {
			return fmt.Errorf("sync header of %s: %w", rf.path, err)
		}
	}
	return nil
}

func (rf *regionFile) close() error {
	if rf.file == nil {
		return nil
	}
	err := rf.file.Sync()
	closeErr := rf.file.Close()
	if err != nil {
		return err
	}
	return closeErr
}

// The region lock is held; an absent record never needs external cleanup.
func (rf *regionFile) chunkExternal(index int) (bool, error) {
	offset := rf.offsets[index]
	if offset == 0 {
		return false, nil
	}
	var flag [1]byte
	if _, err := rf.file.ReadAt(flag[:], int64(offset>>8)*sectorSize+4); err != nil {
		return false, fmt.Errorf("read chunk %d in %s's external flag: %w", index, rf.path, err)
	}
	return flag[0]&externalFlag != 0, nil
}
