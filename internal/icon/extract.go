package icon

import (
	"bytes"
	"debug/pe"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
)

const (
	rtIcon           = 3
	rtGroupIcon      = 14
	maxIconDimension = 2048
)

var pngHeader = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}

// DefaultIconsDir returns the cache directory for extracted game icons.
func DefaultIconsDir(configDir string) string {
	return filepath.Join(configDir, "icons")
}

// ExtractToPNG extracts the highest-resolution icon from exePath and saves it as a PNG at destPNG.
func ExtractToPNG(exePath, destPNG string) error {
	raw, err := ExtractBestIconBytes(exePath)
	if err != nil {
		return err
	}

	var pngBytes []byte
	if bytes.HasPrefix(raw, pngHeader) {
		cfg, err := png.DecodeConfig(bytes.NewReader(raw))
		if err != nil {
			return fmt.Errorf("invalid embedded png icon: %w", err)
		}
		if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxIconDimension || cfg.Height > maxIconDimension {
			return fmt.Errorf("embedded png icon dimensions %dx%d exceed limit", cfg.Width, cfg.Height)
		}
		// Validate full PNG decodability before saving.
		if _, err := png.Decode(bytes.NewReader(raw)); err != nil {
			return fmt.Errorf("invalid embedded png icon: %w", err)
		}
		pngBytes = raw
	} else {
		img, err := decodeDIBIcon(raw)
		if err != nil {
			return fmt.Errorf("decode DIB icon: %w", err)
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			return fmt.Errorf("encode png: %w", err)
		}
		pngBytes = buf.Bytes()
	}

	if err := os.MkdirAll(filepath.Dir(destPNG), 0o755); err != nil {
		return fmt.Errorf("create icon dir: %w", err)
	}
	if err := os.WriteFile(destPNG, pngBytes, 0o644); err != nil {
		return fmt.Errorf("write icon %s: %w", destPNG, err)
	}
	return nil
}

// ExtractBestIconBytes reads the PE resource table of exePath and returns the raw
// icon payload (either a PNG or a Windows DIB BITMAPINFOHEADER blob) of the largest icon.
func ExtractBestIconBytes(exePath string) ([]byte, error) {
	f, err := pe.Open(exePath)
	if err != nil {
		return nil, fmt.Errorf("open PE %s: %w", exePath, err)
	}
	defer f.Close()

	rsrcRVA, rsrcSize := resourceTableRange(f)
	if rsrcRVA == 0 || rsrcSize == 0 {
		return nil, errors.New("no resource table in executable")
	}

	sec := findSectionByRVA(f, rsrcRVA)
	if sec == nil {
		return nil, errors.New("resource section not found")
	}
	secData, err := sec.Data()
	if err != nil {
		return nil, fmt.Errorf("read resource section: %w", err)
	}

	baseOffset := int(rsrcRVA - sec.VirtualAddress)
	if baseOffset < 0 || baseOffset >= len(secData) {
		return nil, errors.New("resource table outside section bounds")
	}
	rsrc := secData[baseOffset:]

	groupData, err := findResourceData(rsrc, sec, secData, rtGroupIcon, 0, false)
	if err != nil {
		return nil, fmt.Errorf("find RT_GROUP_ICON: %w", err)
	}

	bestID, err := pickBestIconID(groupData)
	if err != nil {
		return nil, fmt.Errorf("parse RT_GROUP_ICON: %w", err)
	}

	iconData, err := findResourceData(rsrc, sec, secData, rtIcon, bestID, true)
	if err != nil {
		return nil, fmt.Errorf("find RT_ICON #%d: %w", bestID, err)
	}
	return iconData, nil
}

func resourceTableRange(f *pe.File) (uint32, uint32) {
	switch oh := f.OptionalHeader.(type) {
	case *pe.OptionalHeader32:
		if len(oh.DataDirectory) > pe.IMAGE_DIRECTORY_ENTRY_RESOURCE {
			dd := oh.DataDirectory[pe.IMAGE_DIRECTORY_ENTRY_RESOURCE]
			return dd.VirtualAddress, dd.Size
		}
	case *pe.OptionalHeader64:
		if len(oh.DataDirectory) > pe.IMAGE_DIRECTORY_ENTRY_RESOURCE {
			dd := oh.DataDirectory[pe.IMAGE_DIRECTORY_ENTRY_RESOURCE]
			return dd.VirtualAddress, dd.Size
		}
	}
	return 0, 0
}

func findSectionByRVA(f *pe.File, rva uint32) *pe.Section {
	for _, s := range f.Sections {
		size := s.VirtualSize
		if size == 0 {
			size = s.Size
		}
		if rva >= s.VirtualAddress && rva < s.VirtualAddress+size {
			return s
		}
	}
	return nil
}

type resDirEntry struct {
	NameOrID uint32
	Offset   uint32
}

func readResDirEntries(rsrc []byte, dirOffset uint32) ([]resDirEntry, error) {
	if int(dirOffset)+16 > len(rsrc) {
		return nil, errors.New("resource directory out of bounds")
	}
	numNamed := int(binary.LittleEndian.Uint16(rsrc[dirOffset+12 : dirOffset+14]))
	numID := int(binary.LittleEndian.Uint16(rsrc[dirOffset+14 : dirOffset+16]))
	total := numNamed + numID
	pos := int(dirOffset) + 16
	if pos+total*8 > len(rsrc) {
		return nil, errors.New("resource directory entries out of bounds")
	}
	entries := make([]resDirEntry, total)
	for i := 0; i < total; i++ {
		entries[i] = resDirEntry{
			NameOrID: binary.LittleEndian.Uint32(rsrc[pos+i*8 : pos+i*8+4]),
			Offset:   binary.LittleEndian.Uint32(rsrc[pos+i*8+4 : pos+i*8+8]),
		}
	}
	return entries, nil
}

func readResourceBlob(rsrc []byte, sec *pe.Section, secData []byte, dataEntryOffset uint32) ([]byte, error) {
	if int(dataEntryOffset)+16 > len(rsrc) {
		return nil, errors.New("resource data entry out of bounds")
	}
	dataRVA := binary.LittleEndian.Uint32(rsrc[dataEntryOffset : dataEntryOffset+4])
	size := binary.LittleEndian.Uint32(rsrc[dataEntryOffset+4 : dataEntryOffset+8])
	off := int(dataRVA) - int(sec.VirtualAddress)
	if off < 0 || off+int(size) > len(secData) {
		return nil, errors.New("resource payload out of bounds")
	}
	out := make([]byte, size)
	copy(out, secData[off:off+int(size)])
	return out, nil
}

func findResourceData(rsrc []byte, sec *pe.Section, secData []byte, resType uint32, id uint16, matchID bool) ([]byte, error) {
	level1, err := readResDirEntries(rsrc, 0)
	if err != nil {
		return nil, err
	}
	for _, e1 := range level1 {
		if e1.NameOrID != resType || e1.Offset&0x80000000 == 0 {
			continue
		}
		level2, err := readResDirEntries(rsrc, e1.Offset&0x7fffffff)
		if err != nil {
			return nil, err
		}
		for _, e2 := range level2 {
			if e2.Offset&0x80000000 == 0 {
				continue
			}
			if matchID && e2.NameOrID != uint32(id) {
				continue
			}
			level3, err := readResDirEntries(rsrc, e2.Offset&0x7fffffff)
			if err != nil {
				return nil, err
			}
			for _, e3 := range level3 {
				if e3.Offset&0x80000000 == 0 {
					return readResourceBlob(rsrc, sec, secData, e3.Offset)
				}
			}
		}
	}
	if matchID {
		return nil, fmt.Errorf("resource id %d not found", id)
	}
	return nil, errors.New("resource type not found")
}

func pickBestIconID(group []byte) (uint16, error) {
	if len(group) < 6 {
		return 0, errors.New("group icon header too small")
	}
	resType := binary.LittleEndian.Uint16(group[2:4])
	count := int(binary.LittleEndian.Uint16(group[4:6]))
	if resType != 1 || count <= 0 {
		return 0, fmt.Errorf("unexpected group icon type=%d count=%d", resType, count)
	}
	if len(group) < 6+count*14 {
		return 0, errors.New("group icon directory truncated")
	}

	bestScore := -1
	bestBits := -1
	var bestID uint16
	for i := 0; i < count; i++ {
		ent := group[6+i*14 : 6+(i+1)*14]
		w := int(ent[0])
		if w == 0 {
			w = 256
		}
		h := int(ent[1])
		if h == 0 {
			h = 256
		}
		bits := int(binary.LittleEndian.Uint16(ent[6:8]))
		id := binary.LittleEndian.Uint16(ent[12:14])
		score := w * h
		if score > bestScore || (score == bestScore && bits > bestBits) {
			bestScore = score
			bestBits = bits
			bestID = id
		}
	}
	return bestID, nil
}

func decodeDIBIcon(dib []byte) (image.Image, error) {
	if len(dib) < 40 {
		return nil, errors.New("DIB header too small")
	}
	headerSize := int(binary.LittleEndian.Uint32(dib[0:4]))
	if headerSize < 40 || headerSize > len(dib) {
		return nil, fmt.Errorf("invalid DIB header size %d", headerSize)
	}
	width := int(int32(binary.LittleEndian.Uint32(dib[4:8])))
	totalHeight := int(int32(binary.LittleEndian.Uint32(dib[8:12])))
	bitCount := int(binary.LittleEndian.Uint16(dib[14:16]))
	compression := binary.LittleEndian.Uint32(dib[16:20])
	clrUsed := int(binary.LittleEndian.Uint32(dib[32:36]))

	if width <= 0 || totalHeight <= 0 {
		return nil, fmt.Errorf("invalid icon dimensions %dx%d", width, totalHeight)
	}
	switch bitCount {
	case 1, 4, 8, 24, 32:
	default:
		return nil, fmt.Errorf("unsupported DIB bitCount %d", bitCount)
	}
	// Icon DIBs store XOR mask + 1-bpp AND mask stacked, so biHeight is 2x actual height.
	height := totalHeight / 2
	if height <= 0 {
		height = totalHeight
	}
	if width > maxIconDimension || height > maxIconDimension {
		return nil, fmt.Errorf("DIB icon dimensions %dx%d exceed limit", width, height)
	}
	if compression != 0 && compression != 3 {
		return nil, fmt.Errorf("unsupported DIB compression %d", compression)
	}

	pos := headerSize
	var palette []color.NRGBA
	if bitCount <= 8 {
		numColors := clrUsed
		if numColors == 0 {
			numColors = 1 << bitCount
		}
		if numColors < 0 || numColors > 256 {
			return nil, fmt.Errorf("invalid DIB palette size %d", numColors)
		}
		if pos+numColors*4 > len(dib) {
			return nil, errors.New("DIB palette out of bounds")
		}
		palette = make([]color.NRGBA, numColors)
		for i := 0; i < numColors; i++ {
			b := dib[pos+i*4]
			g := dib[pos+i*4+1]
			r := dib[pos+i*4+2]
			palette[i] = color.NRGBA{R: r, G: g, B: b, A: 255}
		}
		pos += numColors * 4
	}

	xorStride := ((width*bitCount + 31) / 32) * 4
	xorSize := xorStride * height
	if pos+xorSize > len(dib) {
		return nil, errors.New("DIB pixel data out of bounds")
	}
	xorData := dib[pos : pos+xorSize]
	pos += xorSize

	andStride := ((width + 31) / 32) * 4
	var andData []byte
	if pos+andStride*height <= len(dib) {
		andData = dib[pos : pos+andStride*height]
	}

	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	hasAlpha := false

	for y := 0; y < height; y++ {
		srcY := height - 1 - y
		row := xorData[srcY*xorStride : (srcY+1)*xorStride]
		for x := 0; x < width; x++ {
			var px color.NRGBA
			switch bitCount {
			case 32:
				off := x * 4
				px = color.NRGBA{R: row[off+2], G: row[off+1], B: row[off], A: row[off+3]}
				if px.A != 0 {
					hasAlpha = true
				}
			case 24:
				off := x * 3
				px = color.NRGBA{R: row[off+2], G: row[off+1], B: row[off], A: 255}
			case 8:
				idx := int(row[x])
				if idx < len(palette) {
					px = palette[idx]
				}
			case 4:
				idx := int((row[x/2] >> uint(4*(1-(x%2)))) & 0x0f)
				if idx < len(palette) {
					px = palette[idx]
				}
			case 1:
				idx := int((row[x/8] >> uint(7-(x%8))) & 0x01)
				if idx < len(palette) {
					px = palette[idx]
				}
			default:
				return nil, fmt.Errorf("unsupported DIB bitCount %d", bitCount)
			}
			img.SetNRGBA(x, y, px)
		}
	}

	// Apply 1-bpp AND mask if pixel data had no embedded alpha channel.
	if (!hasAlpha || bitCount < 32) && andData != nil {
		for y := 0; y < height; y++ {
			srcY := height - 1 - y
			andRow := andData[srcY*andStride : (srcY+1)*andStride]
			for x := 0; x < width; x++ {
				masked := (andRow[x/8] & (1 << uint(7-(x%8)))) != 0
				c := img.NRGBAAt(x, y)
				if masked {
					c.A = 0
				} else if bitCount == 32 {
					c.A = 255
				}
				img.SetNRGBA(x, y, c)
			}
		}
	}

	return img, nil
}

// IsValidImageFile reports whether path exists and looks like a supported raster image.
func IsValidImageFile(path string) bool {
	p := strings.TrimSpace(path)
	if p == "" {
		return false
	}
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}
