#!/bin/bash
# install.sh - PhoneCam Installation Script

set -e

# Detect OS
if [ -f /etc/os-release ]; then
    . /etc/os-release
    OS=$ID
else
    echo "Unknown OS. Please install dependencies manually."
    exit 1
fi

echo "Installing dependencies for $OS..."

if [ "$OS" == "ubuntu" ] || [ "$OS" == "debian" ]; then
    sudo apt-get update
    sudo apt-get install -y adb v4l2loopback-dkms libavcodec-dev libavutil-dev libswscale-dev golang
elif [ "$OS" == "arch" ]; then
    sudo pacman -Syu --noconfirm android-tools v4l2loopback-dkms ffmpeg go
else
    echo "Unsupported OS: $OS"
    exit 1
fi

# Configure v4l2loopback
if [ ! -f /etc/modules-load.d/phonecam.conf ]; then
    echo "v4l2loopback" | sudo tee /etc/modules-load.d/phonecam.conf
fi

echo "options v4l2loopback devices=1 video_nr=10 card_label='PhoneCam' exclusive_caps=1" | sudo tee /etc/modprobe.d/phonecam.conf

sudo modprobe -r v4l2loopback || true
sudo modprobe v4l2loopback

# Build and Install Daemon
echo "Building daemon..."
go build -o phonecamd ./daemon
sudo cp phonecamd /usr/local/bin/

echo "Installation complete. Device /dev/video10 is ready."
# updated
# v4l2loopback
# udev rules
# idempotent install
# distro support
# chmod fix
# uninstall
# udev cleanup
