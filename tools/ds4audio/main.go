package main

import (
	"context"
	"flag"
	"fmt"

	"os"
	"os/signal"

	"stikku/internal/audio"
	"stikku/internal/gamepad"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		if err == context.Canceled {
			return
		}
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: ds4audio probe | outputs | usb-headset | speaker | headset | stereo [-volume 1..79 speaker, 1..20 headset], or ds4audio stream [-output speaker|headset] [-duration 10s]")
	}
	if args[0] == "probe" && len(args) == 1 {
		devices, err := gamepad.DS4AudioDevices()
		for _, d := range devices {
			switch {
			case d.Bluetooth:
				fmt.Printf("%s Bluetooth: experimental speaker and headset test\n", d.Product)
			case d.Product == "054c:09cc":
				fmt.Printf("%s USB: check Windows Sound for the headset endpoint\n", d.Product)
			default:
				fmt.Printf("%s USB: no audio support assumed\n", d.Product)
			}
		}
		if err == nil && len(devices) == 0 {
			fmt.Println("No DualShock 4 HID interface found.")
		}
		return err
	}
	if args[0] == "usb-headset" && len(args) == 1 {
		return audio.TestUSBHeadset(ctx)
	}
	if args[0] == "outputs" && len(args) == 1 {
		outputs, err := audio.CableOutputs()
		for _, output := range outputs {
			fmt.Printf("%s  %s\n", output.ID, output.Name)
		}
		if err == nil && len(outputs) == 0 {
			fmt.Println("No enabled VB-CABLE playback endpoint detected.")
		}
		return err
	}
	if args[0] == "stream" {
		return runStream(ctx, args[1:])
	}
	output := gamepad.DS4Headset
	switch args[0] {
	case "speaker":
		output = gamepad.DS4Speaker
	case "headset", "stereo":
	default:
		return fmt.Errorf("unknown command %q; use probe, speaker, headset, or stereo", args[0])
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	volume := flags.Int("volume", 10, "speaker 1-79, headset 1-20")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if *volume < 1 || *volume > int(output.MaxVolume()) || flags.NArg() != 0 {
		return fmt.Errorf("use -volume 1..%d with no additional arguments", output.MaxVolume())
	}
	frames, err := audio.EncodeTone(args[0] == "stereo")
	if err != nil {
		return err
	}
	if err := gamepad.PlayDS4Audio(ctx, output, byte(*volume), frames); err != nil {
		return err
	}
	fmt.Println("Windows accepted the HID packets. Confirm the tone on the controller.")
	return nil
}

func runStream(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("stream", flag.ContinueOnError)
	volume := flags.Int("volume", 10, "speaker 1-79, headset 1-20")
	route := flags.String("output", "speaker", "speaker or headset")
	cable := flags.String("cable", "", "VB-CABLE playback endpoint ID from ds4audio outputs")
	duration := flags.Duration("duration", 0, "stop after this duration (0 waits for Ctrl+C)")
	if err := flags.Parse(args); err != nil {
		return err
	}

	var output gamepad.DS4AudioOutput
	switch *route {
	case "speaker":
		output = gamepad.DS4Speaker
	case "headset":
		output = gamepad.DS4Headset
	default:
		return fmt.Errorf("output must be speaker or headset")
	}
	if *volume < 1 || *volume > int(output.MaxVolume()) || *duration < 0 || flags.NArg() != 0 {
		return fmt.Errorf("use a volume between 1 and %d and a non-negative duration", output.MaxVolume())
	}
	ready := func(name string) {
		fmt.Printf("Sending audio from %s to the DS4. Press Ctrl+C to stop.\n", name)
	}
	if *cable != "" {
		return audio.StreamCable(ctx, gamepad.StreamDS4Audio, output, byte(*volume), *duration, ready, *cable)
	}
	return audio.StreamWindows(ctx, gamepad.StreamDS4Audio, output, byte(*volume), *duration, ready, false)
}
