// Runs the real app code against a virtual CoreMIDI source. No instrument or cable is needed.
// CoreMIDI silently drops data from a virtual source after a burst of roughly 80-100 KB, which is far faster than a
// MIDI cable (3,125 bytes per second). Keep the total below that, or the test fails for reasons unrelated to the app.
// Build and run from the repository root on macOS:
//   clang -fobjc-arc -fblocks -framework Cocoa -framework CoreMIDI macos/capture_test.m -o /tmp/capture_test && /tmp/capture_test
#define main studio_app_main
#include "Studio.m"
#include <mach/mach_time.h>
#undef main

static int failures = 0;
static void Check(BOOL ok, NSString *what) {
 printf("%s: %s\n", ok ? "PASS" : "FAIL", what.UTF8String);
 if (!ok) failures++;
}

// Processes main queue work, as the running app does, until the condition holds or time runs out.
static BOOL WaitFor(NSTimeInterval seconds, BOOL (^condition)(void)) {
 NSDate *end = [NSDate dateWithTimeIntervalSinceNow:seconds];
 while (!condition() && end.timeIntervalSinceNow > 0)
  [[NSRunLoop currentRunLoop] runUntilDate:[NSDate dateWithTimeIntervalSinceNow:0.01]];
 return condition();
}

static NSData *Message(NSUInteger length, UInt8 command) {
 NSMutableData *m = [NSMutableData dataWithLength:length];
 UInt8 *b = m.mutableBytes;
 for (NSUInteger i = 0; i < length; i++) b[i] = (UInt8)(i * 37 % 128);
 b[0] = 0xf0; b[1] = 0x42; b[2] = 0x30; b[3] = 0x36; b[4] = command; b[length - 1] = 0xf7;
 return m;
}

static void Play(MIDIEndpointRef source, NSData *data) {
 const NSUInteger chunk = 256;
 for (NSUInteger at = 0; at < data.length; at += chunk) {
  Byte storage[1024];
  MIDIPacketList *list = (MIDIPacketList *)storage;
  MIDIPacket *packet = MIDIPacketListInit(list);
  NSUInteger n = MIN(chunk, data.length - at);
  packet = MIDIPacketListAdd(list, sizeof(storage), packet, mach_absolute_time(), n, (const Byte *)data.bytes + at);
  if (!packet || MIDIReceived(source, list)) { Check(NO, @"virtual source sends data"); return; }
 }
}

int main(void) {
 @autoreleasepool {
  [NSApplication sharedApplication];
  MIDIClientRef client = 0;
  MIDIEndpointRef source = 0;
  if (MIDIClientCreate(CFSTR("Capture test"), NULL, NULL, &client) || MIDISourceCreate(client, CFSTR("Virtual Korg"), &source)) {
   Check(NO, @"create virtual MIDI source");
   return 1;
  }
  Studio *app = [Studio new];
  [app applicationDidFinishLaunching:[NSNotification notificationWithName:@"test" object:nil]];
  NSInteger index = [app.sources indexOfObject:@(source)];
  if (index == NSNotFound) { Check(NO, @"app lists the virtual source"); return 1; }
  [app.inputs selectItemAtIndex:index];

  // Same three message sizes as a full bank dump: drum kits, combinations, programs.
  NSMutableData *dump = [NSMutableData data];
  [dump appendData:Message(967, 0x52)];
  [dump appendData:Message(15550, 0x4d)];
  [dump appendData:Message(18750, 0x4c)];

  // Stop right after the last byte left the instrument, before the app has processed it.
  for (int round = 1; round <= 2; round++) {
   app.captureUnsaved = NO;
   [app startReceive:nil];
   Play(source, dump);
   [app stopTransfer:nil];
   [app stopTransfer:nil]; // A second click must be harmless.
   BOOL stopped = WaitFor(3, ^BOOL { return !app.receiving; });
   BOOL same = [app.capture isEqualToData:dump];
   if (!stopped || !same || app.captureBad || !app.captureUnsaved || !app.save.enabled) {
    Check(NO, [NSString stringWithFormat:@"round %d keeps all data: stopped=%d got %lu of %lu bytes bad=%d unsaved=%d", round, stopped, (unsigned long)app.capture.length, (unsigned long)dump.length, app.captureBad, app.captureUnsaved]);
    break;
   }
   if (round == 2) Check(YES, @"captures stopped immediately keep every byte");
  }

  // A dump cut in the middle of a message must never be offered as a backup.
  app.captureUnsaved = NO;
  [app startReceive:nil];
  Play(source, [dump subdataWithRange:NSMakeRange(0, 5000)]);
  [app stopTransfer:nil];
  WaitFor(3, ^BOOL { return !app.receiving; });
  Check(!app.receiving && app.captureBad && !app.captureUnsaved && !app.save.enabled, @"incomplete capture cannot be saved");

  // Nothing that arrives after the capture ended may change it.
  NSData *single = Message(194, 0x40);
  app.captureUnsaved = NO;
  [app startReceive:nil];
  Play(source, single);
  [app stopTransfer:nil];
  WaitFor(3, ^BOOL { return !app.receiving; });
  Play(source, Message(300, 0x40));
  WaitFor(0.5, ^BOOL { return NO; });
  Check([app.capture isEqualToData:single], @"data after the end of a capture is ignored");

  MIDIEndpointDispose(source);
  MIDIClientDispose(client);
 }
 return failures ? 1 : 0;
}
