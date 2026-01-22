package v4l2

import (
	"fmt"
	"log"
	"os"
	"syscall"
	"unsafe"
)

// Exact ioctl values from your kernel (verified with v4l2sizes.c)
const (
	VIDIOC_S_FMT    = 0xc0d05605
	VIDIOC_REQBUFS  = 0xc0145608
	VIDIOC_QUERYBUF = 0xc0585609
	VIDIOC_QBUF     = 0xc058560f
	VIDIOC_DQBUF    = 0xc0585611
	VIDIOC_STREAMON = 0x40045612
	VIDIOC_STREAMOFF = 0x40045613

	V4L2_BUF_TYPE_VIDEO_OUTPUT = 2
	V4L2_MEMORY_MMAP           = 1
	V4L2_PIX_FMT_YUV420        = 0x32315559 // 'YU12'
	V4L2_FIELD_NONE            = 1
)

// Must match sizeof(struct v4l2_format) = 208
type v4l2Format struct {
	typ uint32
	_   [4]byte  // padding to align union
	// v4l2_pix_format fields (first member of union)
	width        uint32
	height       uint32
	pixelformat  uint32
	field        uint32
	bytesperline uint32
	sizeimage    uint32
	colorspace   uint32
	priv         uint32
	flags        uint32
	ycbcr        uint32
	quantization uint32
	xfer_func    uint32
	_            [152]byte // pad union to 200 bytes total (208 - 8 header)
}

// Must match sizeof(struct v4l2_requestbuffers) = 20
type v4l2RequestBuffers struct {
	count    uint32
	typ      uint32
	memory   uint32
	capabilities uint32
	flags    uint8
	_        [3]byte
}

// Must match sizeof(struct v4l2_buffer) = 88
type v4l2Buffer struct {
	index     uint32
	typ       uint32
	bytesused uint32
	flags     uint32
	field     uint32
	// struct timeval = 16 bytes on 64-bit
	tvSec     int64
	tvUsec    int64
	// struct v4l2_timecode = 16 bytes
	tcType    uint32
	tcFlags   uint32
	tcFrames  uint8
	tcSeconds uint8
	tcMinutes uint8
	tcHours   uint8
	tcUserbits [4]uint8
	sequence  uint32
	memory    uint32
	offset    uint32 // union m.offset
	_         [4]byte
	length    uint32
	reserved2 uint32
	requestFd int32
}

type Sink struct {
	fd      *os.File
	width   int
	height  int
	buffers [][]byte
}

func NewSink(device string) (*Sink, error) {
	f, err := os.OpenFile(device, os.O_RDWR, 0)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", device, err)
	}

	s := &Sink{fd: f, width: 1920, height: 1080}

	if err := s.setFormat(); err != nil {
		f.Close()
		return nil, fmt.Errorf("setFormat: %w", err)
	}
	if err := s.requestAndMapBuffers(); err != nil {
		f.Close()
		return nil, fmt.Errorf("requestAndMapBuffers: %w", err)
	}
	if err := s.streamOn(); err != nil {
		f.Close()
		return nil, fmt.Errorf("streamOn: %w", err)
	}

	return s, nil
}

func (s *Sink) ioctl(req uintptr, arg unsafe.Pointer) error {
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, s.fd.Fd(), req, uintptr(arg))
	if errno != 0 {
		return errno
	}
	return nil
}

func (s *Sink) setFormat() error {
	f := v4l2Format{
		typ:         V4L2_BUF_TYPE_VIDEO_OUTPUT,
		width:       uint32(s.width),
		height:      uint32(s.height),
		pixelformat: V4L2_PIX_FMT_YUV420,
		field:       V4L2_FIELD_NONE,
	}
	// Verify struct size at runtime
	if unsafe.Sizeof(f) != 208 {
		return fmt.Errorf("v4l2Format size mismatch: got %d, want 208", unsafe.Sizeof(f))
	}
	if err := s.ioctl(VIDIOC_S_FMT, unsafe.Pointer(&f)); err != nil {
		return fmt.Errorf("VIDIOC_S_FMT: %w", err)
	}
	log.Printf("V4L2 format set: %dx%d YUV420", s.width, s.height)
	return nil
}

func (s *Sink) requestAndMapBuffers() error {
	req := v4l2RequestBuffers{
		count:  4,
		typ:    V4L2_BUF_TYPE_VIDEO_OUTPUT,
		memory: V4L2_MEMORY_MMAP,
	}
	if unsafe.Sizeof(req) != 20 {
		return fmt.Errorf("v4l2RequestBuffers size mismatch: got %d, want 20", unsafe.Sizeof(req))
	}
	if err := s.ioctl(VIDIOC_REQBUFS, unsafe.Pointer(&req)); err != nil {
		return fmt.Errorf("VIDIOC_REQBUFS: %w", err)
	}
	log.Printf("V4L2 allocated %d buffers", req.count)

	s.buffers = make([][]byte, req.count)
	for i := uint32(0); i < req.count; i++ {
		buf := v4l2Buffer{
			index:  i,
			typ:    V4L2_BUF_TYPE_VIDEO_OUTPUT,
			memory: V4L2_MEMORY_MMAP,
		}
		if unsafe.Sizeof(buf) != 88 {
			return fmt.Errorf("v4l2Buffer size mismatch: got %d, want 88", unsafe.Sizeof(buf))
		}
		if err := s.ioctl(VIDIOC_QUERYBUF, unsafe.Pointer(&buf)); err != nil {
			return fmt.Errorf("VIDIOC_QUERYBUF %d: %w", i, err)
		}

		mapped, err := syscall.Mmap(
			int(s.fd.Fd()),
			int64(buf.offset),
			int(buf.length),
			syscall.PROT_READ|syscall.PROT_WRITE,
			syscall.MAP_SHARED,
		)
		if err != nil {
			return fmt.Errorf("mmap buffer %d: %w", i, err)
		}
		s.buffers[i] = mapped
		log.Printf("V4L2 buffer %d mapped: offset=0x%x length=%d", i, buf.offset, buf.length)

		// Queue all buffers upfront
		if err := s.ioctl(VIDIOC_QBUF, unsafe.Pointer(&buf)); err != nil {
			return fmt.Errorf("initial VIDIOC_QBUF %d: %w", i, err)
		}
	}
	return nil
}

func (s *Sink) streamOn() error {
	typ := uint32(V4L2_BUF_TYPE_VIDEO_OUTPUT)
	if err := s.ioctl(VIDIOC_STREAMON, unsafe.Pointer(&typ)); err != nil {
		return fmt.Errorf("VIDIOC_STREAMON: %w", err)
	}
	log.Println("V4L2 stream on")
	return nil
}

func (s *Sink) WriteFrame(frame []byte) error {
	buf := v4l2Buffer{
		typ:    V4L2_BUF_TYPE_VIDEO_OUTPUT,
		memory: V4L2_MEMORY_MMAP,
	}
	if err := s.ioctl(VIDIOC_DQBUF, unsafe.Pointer(&buf)); err != nil {
		return fmt.Errorf("VIDIOC_DQBUF: %w", err)
	}

	n := copy(s.buffers[buf.index], frame)
	buf.bytesused = uint32(n)

	if err := s.ioctl(VIDIOC_QBUF, unsafe.Pointer(&buf)); err != nil {
		return fmt.Errorf("VIDIOC_QBUF: %w", err)
	}
	return nil
}

func (s *Sink) Close() {
	typ := uint32(V4L2_BUF_TYPE_VIDEO_OUTPUT)
	s.ioctl(VIDIOC_STREAMOFF, unsafe.Pointer(&typ))
	for _, b := range s.buffers {
		if b != nil {
			syscall.Munmap(b)
		}
	}
	s.fd.Close()
}# updated
# pixel format fix
# missing device
# frame rate clamp
# refactor
