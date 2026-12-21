package main

import "fmt"

// The connection test only asks questions, so it can never change the keyboard.
// Source: Korg X5D owner's manual, MIDI Data Format.
const testStepMS = 4000

// testRequests: a universal device inquiry on all channels, then a Korg mode request on the selected channel.
// The first finds a keyboard with another channel, the second needs the same channel and enabled System Exclusive.
func testRequests(ch int) [][]byte {
	return [][]byte{{0xf0, 0x7e, 0x7f, 0x06, 0x01, 0xf7}, {0xf0, 0x42, byte(0x2f + ch), 0x36, 0x12, 0x00, 0xf7}}
}

func isTestReply(step int, m []byte) bool {
	if len(m) < 6 || m[0] != 0xf0 || m[len(m)-1] != 0xf7 {
		return false
	}
	if step == 0 {
		return m[1] == 0x7e && m[3] == 0x06 && m[4] == 0x02
	}
	return m[1] == 0x42 && m[2]&0xf0 == 0x30 && m[3] == 0x36 && m[4] == 0x42
}

// testResult explains the test in plain words. heard means that any MIDI data arrived from the keyboard.
func testResult(ch int, identity, mode []byte, heard bool) (ok bool, result string) {
	switch {
	case mode != nil && int(mode[2])-0x2f == ch:
		return true, fmt.Sprintf("Connection OK. The keyboard answers on MIDI channel %d and both directions work.", ch)
	case identity != nil && identity[2] < 16 && int(identity[2])+1 != ch:
		return false, fmt.Sprintf("The connection works, but the keyboard uses MIDI channel %d and the app is set to %d. Select channel %d and convert the bank again: a .syx file keeps the channel it was made with, and the keyboard ignores other channels.", identity[2]+1, ch, identity[2]+1)
	case identity != nil:
		return false, "The connection works, but the keyboard does not answer Korg requests. Enable System Exclusive (EX: ENA) in the GLOBAL mode of the keyboard and test again."
	case heard:
		return false, "Data arrives from the keyboard, but the keyboard does not answer. The connection to the keyboard is the problem: the plug marked OUT must be in MIDI IN of the keyboard. Also check the MIDI output in the app, the MIDI channel, and that System Exclusive is enabled (EX: ENA) in GLOBAL mode."
	}
	return false, noReplyHelp + " If you pressed a key during the test, it did not arrive either, so check the plugs, the switch and the driver of the interface first."
}

// replyStatus returns the function code of a Korg answer to written data, or 0 for anything else.
func replyStatus(m []byte) byte {
	if len(m) != 6 || m[0] != 0xf0 || m[1] != 0x42 || m[2]&0xf0 != 0x30 || m[3] != 0x36 || m[5] != 0xf7 {
		return 0
	}
	switch m[4] {
	case 0x21, 0x22, 0x23, 0x24, 0x26:
		return m[4]
	}
	return 0
}
func replyRefused(status byte) bool { return status == 0x22 || status == 0x24 || status == 0x26 }

// expectedReplies counts the messages that the keyboard answers according to the manual.
func expectedReplies(messages [][]byte) int {
	n := 0
	for _, m := range messages {
		if expectedAck(m) != 0 {
			n++
		}
	}
	return n
}

// sendResult tells what is known after a transfer that did not wait for each reply.
func sendResult(listened bool, expected, confirmed, refused int) string {
	switch {
	case !listened || expected == 0:
		return "The keyboard's answer was not checked, so acceptance is UNVERIFIED. Verify the sounds on the keyboard."
	case refused > 0:
		return fmt.Sprintf("WARNING: the keyboard REFUSED %d of %d messages. Turn off memory protection in the GLOBAL mode of the keyboard and send the file again. If it is off, the data was probably damaged on the way: use slow mode.", refused, expected)
	case confirmed >= expected:
		return fmt.Sprintf("The keyboard confirmed all %d messages.", expected)
	case confirmed > 0:
		return fmt.Sprintf("WARNING: the keyboard confirmed only %d of %d messages. Some data was probably lost: use slow mode and a pause between messages of at least 250 ms.", confirmed, expected)
	}
	return "WARNING: no answer from the keyboard, so it is not known if the data arrived. This is normal if MIDI OUT of the keyboard is not connected. Check the sounds on the keyboard. If they did not change, use Test connection, then send again in slow mode with processing confirmation off."
}

const cableHelp = "The plug marked OUT goes into MIDI IN of the keyboard, and the plug marked IN goes into MIDI OUT. On a Roland UM-ONE mk2, the switch must be on COMP with the Roland driver installed, or on TAB to use the driver built into the system. Unplug USB before you move the switch."
