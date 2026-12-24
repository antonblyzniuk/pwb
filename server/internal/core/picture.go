package core

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"io"
	"strings"
)

// Uploaded pictures are checked before they go to Cloudinary, which looks at them properly. This
// follows the library that the first version used (Pillow): PNG files are read to the end, other
// files are recognised by their start.

// Of a profile picture the name counts too.
const pictureEndings = "bmp, dib, gif, jfif, jpe, jpg, jpeg, pbm, pgm, ppm, pnm, pfm, png, apng, blp, bufr, cur, pcx, dcx, dds, ps, eps, fit, fits, " +
	"fli, flc, ftc, ftu, gbr, grib, h5, hdf, jp2, j2k, jpc, jpf, jpx, j2c, icns, ico, im, iim, mpg, mpeg, tif, tiff, mpo, msp, palm, pcd, pdf, pxr, psd, " +
	"qoi, bw, rgb, rgba, sgi, ras, tga, icb, vda, vst, webp, wmf, emf, xbm, xpm"

func checkPicture(u *Upload) string {
	if u.Size == 0 {
		return "The submitted file is empty."
	}
	if !u.IsPicture() {
		return "Upload a valid image. The file you uploaded was either not an image or a corrupted image."
	}
	ending := ""
	if dot := strings.LastIndexByte(u.Name, '.'); dot > 0 {
		ending = u.Name[dot+1:]
	}
	for known := range strings.SplitSeq(pictureEndings, ", ") {
		if strings.EqualFold(known, ending) {
			return ""
		}
	}
	return "File extension “" + strings.ToLower(ending) + "” is not allowed. Allowed extensions are: " + pictureEndings + "."
}

const maxPixels = 2 * (1024 * 1024 * 1024 / 4 / 3)

// IsPicture says whether the file is an image that isn't cut off.
func (u *Upload) IsPicture() bool {
	in := bufio.NewReader(u.Open())
	head, _ := in.Peek(32)
	starts := func(magic ...string) bool {
		for _, m := range magic {
			if bytes.HasPrefix(head, []byte(m)) {
				return true
			}
		}
		return false
	}
	switch {
	case starts("\x89PNG\r\n\x1a\n"):
		return isPNG(in)
	case starts("\xff\xd8\xff"):
		return isJPEG(in)
	case starts("GIF87a", "GIF89a"):
		return len(head) >= 14
	case starts("RIFF") && len(head) >= 20:
		return string(head[8:15]) == "WEBPVP8" && int64(binary.LittleEndian.Uint32(head[4:]))+8 <= u.Size
	case starts("BM"):
		return u.Size > 26 && len(head) > 18 && binary.LittleEndian.Uint32(head[14:]) >= 12
	case len(head) >= 12 && string(head[4:8]) == "ftyp":
		return bytes.HasPrefix(head[8:], []byte("avif")) || bytes.HasPrefix(head[8:], []byte("avis")) || bytes.HasPrefix(head[8:], []byte("mif1"))
	case starts("II*\x00", "MM\x00*", "II+\x00", "MM\x00+", "II\xbc\x01"): // TIFF
		return u.Size > 16
	case starts("\x00\x00\x01\x00", "\x00\x00\x02\x00"): // ICO, CUR
		return len(head) >= 22 && head[4] > 0
	case starts("\xff\x4f\xff\x51", "\x00\x00\x00\x0cjP  \r\n\x87\n", "8BPS\x00\x01", "qoif", "%!PS", "DDS ", "icns", "\x59\xa6\x6a\x95", "\x01\xda", "/* XPM */"):
		return len(head) >= 14
	case len(head) > 6 && head[0] == 'P' && strings.IndexByte("123456fFyY", head[1]) >= 0:
		return strings.IndexByte(" \t\n\r#", head[2]) >= 0 // PBM, PGM, PPM
	}
	return false
}

func isPNG(in *bufio.Reader) bool {
	_, _ = in.Discard(8)
	data := false
	for first := true; ; first = false {
		var head [8]byte
		if _, err := io.ReadFull(in, head[:]); err != nil {
			return false
		}
		length, name := binary.BigEndian.Uint32(head[:]), string(head[4:])
		if first {
			var size [8]byte
			start, err := in.Peek(8)
			if name != "IHDR" || length != 13 || err != nil {
				return false
			}
			copy(size[:], start)
			w, h := uint64(binary.BigEndian.Uint32(size[:])), uint64(binary.BigEndian.Uint32(size[4:]))
			if w == 0 || h == 0 || w*h > maxPixels {
				return false
			}
		}
		if name == "IEND" {
			return data
		}
		data = data || name == "IDAT"
		sum := crc32.NewIEEE()
		_, _ = sum.Write(head[4:])
		if n, err := io.CopyN(sum, in, int64(length)); err != nil || n != int64(length) {
			return false
		}
		var want [4]byte
		if _, err := io.ReadFull(in, want[:]); err != nil || binary.BigEndian.Uint32(want[:]) != sum.Sum32() {
			return false
		}
	}
}

// isJPEG reads the segments up to where the picture itself begins.
func isJPEG(in *bufio.Reader) bool {
	_, _ = in.Discard(2)
	size := false
	for {
		c, err := in.ReadByte()
		if err != nil {
			return false
		}
		if c != 0xff {
			continue
		}
		for c == 0xff {
			if c, err = in.ReadByte(); err != nil {
				return false
			}
		}
		if c == 0 || c == 1 || c >= 0xd0 && c <= 0xd9 {
			continue
		}
		var length [2]byte
		if _, err := io.ReadFull(in, length[:]); err != nil {
			return false
		}
		n := int(binary.BigEndian.Uint16(length[:])) - 2
		if n < 0 {
			return false
		}
		if c >= 0xc0 && c <= 0xcf && c != 0xc4 && c != 0xc8 && c != 0xcc {
			frame, err := in.Peek(6)
			if err != nil {
				return false
			}
			size = binary.BigEndian.Uint16(frame[3:]) > 0 // (width; the height may follow later)
		}
		if _, err := in.Discard(n); err != nil {
			return false
		}
		if c == 0xda {
			return size
		}
	}
}
