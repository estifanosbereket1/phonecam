package decode

/*
#cgo pkg-config: libavcodec libavutil libswscale
#include <libavcodec/avcodec.h>
#include <libavutil/imgutils.h>
#include <libswscale/swscale.h>
#include <stdlib.h>
*/
import "C"
import (
	"fmt"
	"unsafe"
)

type Decoder struct {
	codec   *C.AVCodec
	context *C.AVCodecContext
	frame   *C.AVFrame
	packet  *C.AVPacket
}

func NewDecoder() (*Decoder, error) {
	d := &Decoder{}

	d.codec = C.avcodec_find_decoder(C.AV_CODEC_ID_H264)
	if d.codec == nil {
		return nil, fmt.Errorf("H.264 codec not found")
	}

	d.context = C.avcodec_alloc_context3(d.codec)
	if d.context == nil {
		return nil, fmt.Errorf("could not allocate codec context")
	}

	if C.avcodec_open2(d.context, d.codec, nil) < 0 {
		return nil, fmt.Errorf("could not open codec")
	}

	d.frame = C.av_frame_alloc()
	if d.frame == nil {
		return nil, fmt.Errorf("could not allocate frame")
	}

	d.packet = C.av_packet_alloc()
	if d.packet == nil {
		return nil, fmt.Errorf("could not allocate packet")
	}

	return d, nil
}

func (d *Decoder) Decode(data []byte) ([]byte, error) {
	if len(data) == 0 {
		return nil, nil
	}

	cData := C.CBytes(data)
	defer C.free(cData)

	d.packet.data = (*C.uint8_t)(cData)
	d.packet.size = C.int(len(data))

	ret := C.avcodec_send_packet(d.context, d.packet)
	if ret < 0 {
		fmt.Printf("send_packet ret=%d size=%d first4=%x\n", ret, len(data), data[:4])
		return nil, nil
	}

	ret = C.avcodec_receive_frame(d.context, d.frame)
	if ret < 0 {
		fmt.Printf("receive_frame ret=%d (EAGAIN=-11, need more packets)\n", ret)
		return nil, nil
	}

	fmt.Printf("GOT FRAME: %dx%d fmt=%d linesize=%d/%d/%d\n",
		d.frame.width, d.frame.height, d.frame.format,
		d.frame.linesize[0], d.frame.linesize[1], d.frame.linesize[2])

	width := int(d.frame.width)
	height := int(d.frame.height)
	yStride := int(d.frame.linesize[0])
	uStride := int(d.frame.linesize[1])
	vStride := int(d.frame.linesize[2])

	ySize := width * height
	uvSize := (width / 2) * (height / 2)
	out := make([]byte, ySize+2*uvSize)

	yDst := out[:ySize]
	for row := 0; row < height; row++ {
		src := unsafe.Slice((*byte)(unsafe.Pointer(
			uintptr(unsafe.Pointer(d.frame.data[0]))+uintptr(row*yStride),
		)), width)
		copy(yDst[row*width:], src)
	}

	uDst := out[ySize : ySize+uvSize]
	for row := 0; row < height/2; row++ {
		src := unsafe.Slice((*byte)(unsafe.Pointer(
			uintptr(unsafe.Pointer(d.frame.data[1]))+uintptr(row*uStride),
		)), width/2)
		copy(uDst[row*(width/2):], src)
	}

	vDst := out[ySize+uvSize:]
	for row := 0; row < height/2; row++ {
		src := unsafe.Slice((*byte)(unsafe.Pointer(
			uintptr(unsafe.Pointer(d.frame.data[2]))+uintptr(row*vStride),
		)), width/2)
		copy(vDst[row*(width/2):], src)
	}

	return out, nil
}

func (d *Decoder) Close() {
	if d.packet != nil {
		C.av_packet_free(&d.packet)
	}
	if d.frame != nil {
		C.av_frame_free(&d.frame)
	}
	if d.context != nil {
		C.avcodec_free_context(&d.context)
	}
}# updated
# buffering
# error propagation
# frame drop
# resolution
