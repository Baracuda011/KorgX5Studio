// Runs the real app code against a virtual CoreMIDI instrument. No keyboard or cable is needed.
// CoreMIDI silently drops data from a virtual source after a large burst, which no MIDI cable can produce. Play therefore
// sends at twice the speed of a cable (3,125 bytes per second).
// Build and run from the repository root on macOS. The shared core must be at Contents/MacOS/korg-core next to the test:
//   mkdir -p /tmp/korg/Contents/MacOS && go build -o /tmp/korg/Contents/MacOS/korg-core .
//   clang -fobjc-arc -fblocks -framework Cocoa -framework CoreMIDI macos/capture_test.m -o /tmp/korg/capture_test && /tmp/korg/capture_test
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
  // No wait after the last part: the caller must be able to stop while it is still on its way.
  if (at + n < data.length) WaitFor(n / 6250.0, ^BOOL { return NO; });
 }
}

// Sends three messages to the virtual instrument and returns the time it took.
static NSTimeInterval SendAll(Studio *app, NSArray<NSData *> *messages, BOOL slow) {
 app.slow.state = slow ? NSControlStateValueOn : NSControlStateValueOff;
 NSDate *start = [NSDate date];
 [app startSending:messages ackCodes:@[@0, @0, @0] name:@"test" delay:10];
 WaitFor(30, ^BOOL { return !app.sending; });
 return -start.timeIntervalSinceNow;
}

// Interruptions in the middle of a message: short, medium and long, in seconds.
static const NSTimeInterval gaps[] = {0.1, 0.5, 2};

int main(void) {
 @autoreleasepool {
  [NSApplication sharedApplication];
  MIDIClientRef client = 0;
  MIDIEndpointRef source = 0;
  if (MIDIClientCreate(CFSTR("Capture test"), NULL, NULL, &client) || MIDISourceCreate(client, CFSTR("Virtual Korg"), &source)) {
   Check(NO, @"create virtual MIDI source");
   return 1;
  }
  NSMutableData *arrived = [NSMutableData data];
  MIDIEndpointRef destination = 0;
  OSStatus made = MIDIDestinationCreateWithBlock(client, CFSTR("Virtual Korg"), &destination, ^(const MIDIPacketList *list, void *ref) {
   const MIDIPacket *packet = &list->packet[0];
   for (UInt32 i = 0; i < list->numPackets; i++) {
    @synchronized (arrived) { [arrived appendBytes:packet->data length:packet->length]; }
    packet = MIDIPacketNext(packet);
   }
  });
  if (made) { Check(NO, @"create virtual MIDI destination"); return 1; }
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
   if (!stopped || !same || app.captureBad || app.captureProblems.length || !app.captureUnsaved || !app.save.enabled) {
    Check(NO, [NSString stringWithFormat:@"round %d keeps all data: stopped=%d got %lu of %lu bytes bad=%d unsaved=%d problems=%@", round, stopped, (unsigned long)app.capture.length, (unsigned long)dump.length, app.captureBad, app.captureUnsaved, app.captureProblems]);
    break;
   }
   if (round == 2) Check(YES, @"captures stopped immediately keep every byte");
  }

  // A dump cut in the middle of a message must never be offered as a backup.
  app.captureUnsaved = NO;
  [app startReceive:nil];
  Play(source, [dump subdataWithRange:NSMakeRange(0, 2000)]);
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
  Check([app.capture isEqualToData:single], [NSString stringWithFormat:@"data after the end of a capture is ignored: %lu bytes", (unsigned long)app.capture.length]);

  // A cable that loses bytes can leave a correctly framed message that is too short.
  app.captureUnsaved = NO;
  [app startReceive:nil];
  Play(source, Message(960, 0x52));
  [app stopTransfer:nil];
  WaitFor(3, ^BOOL { return !app.receiving; });
  Check(!app.captureBad && [app.captureProblems containsString:@"960 bytes instead of 967"], [NSString stringWithFormat:@"lost bytes are reported: %lu bytes, %@", (unsigned long)app.capture.length, app.captureProblems]);
  app.captureUnsaved = NO;

  // An interruption without loss, in the middle of a message, must not damage a capture.
  for (int i = 0; i < 3; i++) {
   NSData *bank = Message(967, 0x52);
   [app startReceive:nil];
   Play(source, [bank subdataWithRange:NSMakeRange(0, 500)]);
   WaitFor(gaps[i], ^BOOL { return NO; });
   Play(source, [bank subdataWithRange:NSMakeRange(500, 467)]);
   [app stopTransfer:nil];
   WaitFor(3, ^BOOL { return !app.receiving; });
   Check([app.capture isEqualToData:bank] && !app.captureBad && !app.captureProblems.length, [NSString stringWithFormat:@"receive with a %.1f s interruption keeps every byte: %lu of 967", gaps[i], (unsigned long)app.capture.length]);
   app.captureUnsaved = NO;
  }

  // Slow mode must deliver exactly the same bytes as a normal send, only later.
  index = [app.destinations indexOfObject:@(destination)];
  if (index == NSNotFound) { Check(NO, @"app lists the virtual destination"); return 1; }
  [app.outputs selectItemAtIndex:index];
  NSArray<NSData *> *messages = @[Message(8, 0x4e), Message(967, 0x52), Message(5000, 0x40)];
  NSMutableData *expected = [NSMutableData data];
  for (NSData *m in messages) [expected appendData:m];
  for (int slow = 0; slow <= 1; slow++) {
   @synchronized (arrived) { [arrived setLength:0]; }
   NSTimeInterval took = SendAll(app, messages, slow);
   WaitFor(0.5, ^BOOL { return NO; });
   BOOL same;
   NSUInteger got;
   @synchronized (arrived) { same = [arrived isEqualToData:expected]; got = arrived.length; }
   Check(same && !app.sending && app.index == 3, [NSString stringWithFormat:@"%@ send delivers every byte: %lu of %lu in %.1f s", slow ? @"slow" : @"normal", (unsigned long)got, (unsigned long)expected.length, took]);
   if (slow) Check(took >= expected.length / 3125.0, @"slow send stays below the speed of a MIDI cable");
  }

  // The main thread is blocked twice in the middle of a message, as when the computer is busy.
  for (int i = 0; i < 3; i++) {
   @synchronized (arrived) { [arrived setLength:0]; }
   [app startSending:messages ackCodes:@[@0, @0, @0] name:@"test" delay:10];
   NSUInteger stopsAt[] = {400, 3000};
   for (int k = 0; k < 2; k++) {
    NSUInteger at = stopsAt[k];
    WaitFor(10, ^BOOL { @synchronized (arrived) { return arrived.length > at; } });
    [NSThread sleepForTimeInterval:gaps[i]];
   }
   WaitFor(30, ^BOOL { return !app.sending; });
   WaitFor(0.5, ^BOOL { return NO; });
   @synchronized (arrived) {
    Check(!app.sending && [arrived isEqualToData:expected], [NSString stringWithFormat:@"slow send with two %.1f s interruptions delivers every byte: %lu of %lu", gaps[i], (unsigned long)arrived.length, (unsigned long)expected.length]);
   }
  }

  // Stop during a slow send finishes the started message and sends nothing more.
  @synchronized (arrived) { [arrived setLength:0]; }
  [app startSending:messages ackCodes:@[@0, @0, @0] name:@"test" delay:10];
  WaitFor(5, ^BOOL { @synchronized (arrived) { return arrived.length > 200; } });
  [app stopTransfer:nil];
  WaitFor(5, ^BOOL { return !app.sending; });
  WaitFor(0.5, ^BOOL { return NO; });
  @synchronized (arrived) {
   Check(!app.sending && !app.inFlight && !app.awake && [arrived isEqualToData:[expected subdataWithRange:NSMakeRange(0, 975)]], [NSString stringWithFormat:@"stop during a slow send ends after a complete message: %lu bytes", (unsigned long)arrived.length]);
  }

  MIDIEndpointDispose(destination);
  MIDIEndpointDispose(source);
  MIDIClientDispose(client);
 }
 return failures ? 1 : 0;
}
