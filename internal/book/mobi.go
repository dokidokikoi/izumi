package book

import (
	"encoding/binary"
	"errors"
	"os"

	"golang.org/x/text/encoding/charmap"
)

const (
	maxMOBIHeaderBytes = 8 << 20
	mobiCoverUnset     = 0xffffffff
)

type mobiRecordOffsets struct {
	offsets []uint32
	fileLen int64
}

func readMOBIRecordOffsets(f *os.File) (*mobiRecordOffsets, error) {
	var pdb [78]byte
	if _, err := f.ReadAt(pdb[:], 0); err != nil {
		return nil, err
	}
	numRecords := int(binary.BigEndian.Uint16(pdb[76:78]))
	if numRecords <= 0 {
		return nil, errors.New("mobi 没有记录")
	}
	table := make([]byte, (numRecords+1)*4)
	if _, err := f.ReadAt(table, 78); err != nil {
		return nil, err
	}
	offsets := make([]uint32, numRecords+1)
	for i := range offsets {
		offsets[i] = binary.BigEndian.Uint32(table[i*4 : i*4+4])
	}
	stat, err := f.Stat()
	if err != nil {
		return nil, err
	}
	return &mobiRecordOffsets{offsets: offsets, fileLen: stat.Size()}, nil
}

func (m *mobiRecordOffsets) readRecord(f *os.File, index int, limit int64) ([]byte, error) {
	if index < 0 || index+1 >= len(m.offsets) {
		return nil, os.ErrNotExist
	}
	start := int64(m.offsets[index])
	end := int64(m.offsets[index+1])
	if start < 0 || end <= start || end > m.fileLen {
		return nil, os.ErrNotExist
	}
	size := end - start
	if size > limit {
		size = limit
	}
	buf := make([]byte, size)
	if _, err := f.ReadAt(buf, start); err != nil {
		return nil, err
	}
	return buf, nil
}

func inspectMOBI(filePath string, info *BookInfo) error {
	f, err := os.Open(filePath)
	if err != nil {
		return err
	}
	defer f.Close()

	recs, err := readMOBIRecordOffsets(f)
	if err != nil {
		return err
	}
	rec0, err := recs.readRecord(f, 0, maxMOBIHeaderBytes)
	if err != nil {
		return err
	}
	if len(rec0) < 16 || string(rec0[16:20]) != "MOBI" {
		return errors.New("缺少 MOBI 头")
	}
	be32 := func(off int) uint32 {
		if off < 0 || off+4 > len(rec0) {
			return 0
		}
		return binary.BigEndian.Uint32(rec0[off : off+4])
	}
	encoding := be32(28)
	mobiLen := int(be32(20))
	titleOffset := int(be32(84))
	titleLength := int(be32(88))
	exthFlag := be32(128)
	resourceStart := be32(108)

	decode := func(b []byte) string {
		if len(b) == 0 {
			return ""
		}
		if encoding == 1252 {
			if out, err := charmap.Windows1252.NewDecoder().Bytes(b); err == nil {
				return trimNull(string(out))
			}
		}
		return trimNull(string(b))
	}

	if titleOffset >= 0 && titleLength > 0 && titleOffset+titleLength <= len(rec0) {
		info.Title = decode(rec0[titleOffset : titleOffset+titleLength])
	}
	coverOffset := int64(-1)
	if exthFlag&0x40 != 0 {
		exthStart := 16 + mobiLen
		if exthStart+12 <= len(rec0) && string(rec0[exthStart:exthStart+4]) == "EXTH" {
			exth := rec0[exthStart:]
			count := int(binary.BigEndian.Uint32(exth[8:12]))
			pos := 12
			creators := []string{}
			for i := 0; i < count && pos+8 <= len(exth); i++ {
				typ := binary.BigEndian.Uint32(exth[pos : pos+4])
				length := int(binary.BigEndian.Uint32(exth[pos+4 : pos+8]))
				if length < 8 || pos+length > len(exth) {
					break
				}
				data := exth[pos+8 : pos+length]
				pos += length
				switch typ {
				case 100:
					creators = append(creators, cleanText(decode(data)))
				case 101:
					info.Publisher = cleanText(decode(data))
				case 103:
					info.Description = cleanText(decode(data))
				case 104:
					info.ISBN = cleanText(decode(data))
				case 503:
					if t := cleanText(decode(data)); t != "" {
						info.Title = t
					}
				case 524:
					if l := cleanText(decode(data)); l != "" {
						info.Language = l
					}
				case 201:
					if len(data) >= 4 {
						coverOffset = int64(binary.BigEndian.Uint32(data[:4]))
					}
				case 202:
					if coverOffset < 0 && len(data) >= 4 {
						coverOffset = int64(binary.BigEndian.Uint32(data[:4]))
					}
				}
			}
			if len(creators) > 0 {
				info.Author = joinUnique(creators, ", ")
			}
		}
	}

	if coverOffset >= 0 && coverOffset != mobiCoverUnset {
		idx := int(resourceStart) + int(coverOffset)
		if data, err := recs.readRecord(f, idx, maxCoverBytes); err == nil {
			info.CoverJPEG = normalizeCover(data)
		}
	}
	return nil
}
