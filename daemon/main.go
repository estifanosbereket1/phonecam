package main

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"log"
	"net"
	"os/exec"
	"time"

	"github.com/phonecam/decode"
	"github.com/phonecam/v4l2"
)

const adbPort = 8888

func main() {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Create the v4l2 sink once and keep it alive forever
	sink, err := v4l2.NewSink("/dev/video10")
	if err != nil {
		log.Fatalf("v4l2 sink init failed: %v", err)
	}
	defer sink.Close()
	log.Println("V4L2 sink ready")

	waitForDevice(ctx)
	forwardPort(ctx)

	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		log.Println("Connecting to stream...")
		err := runStream(ctx, sink)
		if err != nil {
			log.Printf("Stream error: %v, reconnecting in 500ms", err)
		}
		time.Sleep(500 * time.Millisecond)
	}
}

func waitForDevice(ctx context.Context) {
	for {
		cmd := exec.CommandContext(ctx, "adb", "wait-for-device")
		if err := cmd.Run(); err == nil {
			return
		}
		time.Sleep(2 * time.Second)
	}
}

func forwardPort(ctx context.Context) {
	out, err := exec.CommandContext(ctx, "adb", "forward",
		fmt.Sprintf("tcp:%d", adbPort),
		fmt.Sprintf("tcp:%d", adbPort),
	).CombinedOutput()
	if err != nil {
		log.Printf("adb forward failed: %v: %s", err, out)
	} else {
		log.Printf("adb forward OK: %s", out)
	}
}

func runStream(ctx context.Context, sink *v4l2.Sink) error {
	conn, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", adbPort))
	if err != nil {
		return fmt.Errorf("dial: %w", err)
	}
	defer conn.Close()
	log.Println("Connected to Android stream")

	// Fresh decoder on every reconnect so SPS/PPS are re-read cleanly
	decoder, err := decode.NewDecoder()
	if err != nil {
		return fmt.Errorf("decoder init: %w", err)
	}
	defer decoder.Close()

	log.Println("Pipeline ready — streaming to /dev/video10")

	for {
		select {
		case <-ctx.Done():
			return nil
		default:
		}

		var length uint32
		if err := binary.Read(conn, binary.BigEndian, &length); err != nil {
			return fmt.Errorf("read length: %w", err)
		}
		if length == 0 || length > 4*1024*1024 {
			return fmt.Errorf("suspicious NAL length: %d", length)
		}

		nalUnit := make([]byte, length)
		if _, err := io.ReadFull(conn, nalUnit); err != nil {
			return fmt.Errorf("read NAL unit: %w", err)
		}

		frame, err := decoder.Decode(nalUnit)
		if err != nil {
			log.Printf("decode warning: %v", err)
			continue
		}
		if frame != nil {
			if err := sink.WriteFrame(frame); err != nil {
				log.Printf("v4l2 write warning: %v", err)
			}
		}
	}
}# updated
# disconnect fix
# refactor
# health check
# logging
# version flag
# quiet mode
# shutdown handler
# error messages
# tcp fallback
# port conflict
# connection mode
# adb error
# auto reconnect
# debounce
# adb refactor
# cleanup
