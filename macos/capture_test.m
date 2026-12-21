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

// A keyboard reply with valid packed data: the first byte of every group of eight holds the high bits, here zero.
static NSData *Reply(NSUInteger length, UInt8 command, NSUInteger header) {
 NSMutableData *m = [NSMutableData dataWithLength:length];
 UInt8 *b = m.mutableBytes;
 b[0] = 0xf0; b[1] = 0x42; b[2] = 0x30; b[3] = 0x36; b[4] = command; b[length - 1] = 0xf7;
 for (NSUInteger i = header; i < length - 1; i++) if ((i - header) % 8) b[i] = (UInt8)(32 + i * 37 % 90);
 return m;
}

// Answers each read request once, as the keyboard does, until the reading ends.
static void AnswerRequests(Studio *app, MIDIEndpointRef source, NSMutableData *arrived, NSArray<NSData *> *replies) {
 @synchronized (arrived) { [arrived setLength:0]; }
 [app beginRead];
 for (NSUInteger i = 0; i < replies.count && app.sending; i++) {
  WaitFor(5, ^BOOL { if (!app.sending) return YES; @synchronized (arrived) { return arrived.length >= 7 * (i + 1); } });
  if (app.sending) Play(source, replies[i]);
 }
 WaitFor(5, ^BOOL { return !app.sending; });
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
  Check([app driver:source].length>0, [NSString stringWithFormat:@"driver of an endpoint can be read: %@", [app driver:source]]);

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

  // Reading the keyboard: documented requests in order, then a backup with exactly the received bytes.
  NSArray<NSData *> *replies = @[Reply(967, 0x52, 6), Reply(15550, 0x4d, 6), Reply(18750, 0x4c, 6), Reply(41, 0x55, 6), Reply(244, 0x68, 5), Reply(39, 0x51, 6)];
  NSMutableData *memory = [NSMutableData data], *requests = [NSMutableData data];
  for (NSData *m in replies) [memory appendData:m];
  const UInt8 codes[] = {0x0d, 0x1d, 0x1c, 0x06, 0x33, 0x0e};
  for (int i = 0; i < 6; i++) { UInt8 m[] = {0xf0, 0x42, 0x30, 0x36, codes[i], 0, 0xf7}; [requests appendBytes:m length:sizeof(m)]; }
  __block int finished = 0;
  app.onReadDone = ^{ finished++; };
  AnswerRequests(app, source, arrived, replies);
  @synchronized (arrived) { Check([arrived isEqualToData:requests], @"reading sends only the six documented requests"); }
  Check(finished == 1 && !app.reading && [app.readReplies isEqualToData:memory], [NSString stringWithFormat:@"reading keeps every byte: %lu of %lu", (unsigned long)app.readReplies.length, (unsigned long)memory.length]);
  NSString *all = [@"" stringByPaddingToLength:203 withString:@"1" startingAtIndex:0];
  NSString *none = [@"" stringByPaddingToLength:202 withString:@"0" startingAtIndex:0];
  Check([[app buildBackup:all] isEqualToData:memory], @"full backup contains exactly the received data");
  Check([[app buildBackup:[none stringByAppendingString:@"1"]] isEqualToData:replies[5]], @"backup of the global settings only");
  NSData *oneProgram = [app buildBackup:[@"1" stringByAppendingString:none]];
  Check(oneProgram.length == 210, [NSString stringWithFormat:@"backup of one program: %lu bytes", (unsigned long)oneProgram.length]);

  // Lost data or a refusal must never look like a finished backup.
  AnswerRequests(app, source, arrived, @[Reply(959, 0x52, 6)]);
  Check(finished == 1 && !app.reading && !app.sending && app.index == 0, @"reading stops when the cable loses data");
  const UInt8 refusal[] = {0xf0, 0x42, 0x30, 0x36, 0x24, 0xf7};
  AnswerRequests(app, source, arrived, @[replies[0], [NSData dataWithBytes:refusal length:6]]);
  Check(finished == 1 && !app.reading && !app.sending && app.index == 1, @"reading stops when the keyboard refuses");

  // Without strict confirmation the app still counts replies, and they never change what is sent.
  app.slow.state = NSControlStateValueOff;
  UInt8 answer[] = {0xf0, 0x42, 0x30, 0x36, 0x23, 0xf7};
  NSData *good = [NSData dataWithBytes:answer length:6];
  answer[4] = 0x24;
  NSData *bad = [NSData dataWithBytes:answer length:6];
  NSArray<NSData *> *two = @[Message(967, 0x52), Message(967, 0x52)];
  NSMutableData *both = [NSMutableData dataWithData:two[0]];
  [both appendData:two[1]];
  NSArray *cases = @[@[@"confirmed all 2", good, good], @[@"REFUSED 1 of 2", bad, good], @[@"no answer from the keyboard"]];
  for (NSArray *c in cases) {
   @synchronized (arrived) { [arrived setLength:0]; }
   [app startSending:two ackCodes:@[@0x23, @0x23] name:@"test" delay:10];
   WaitFor(10, ^BOOL { return app.waiting; });
   for (NSUInteger i = 1; i < c.count; i++) Play(source, c[i]);
   WaitFor(8, ^BOOL { return !app.sending; });
   NSString *log = app.activity.string;
   NSString *last = [log substringFromIndex:log.length > 700 ? log.length - 700 : 0];
   BOOL same;
   @synchronized (arrived) { same = [arrived isEqualToData:both]; }
   Check(!app.sending && !app.inputPort && same && [last containsString:c[0]], [NSString stringWithFormat:@"result after a send without strict confirmation: %@", c[0]]);
  }

  // The connection test sends only two questions and explains every combination of answers.
  const UInt8 ask[] = {0xf0, 0x7e, 0x7f, 6, 1, 0xf7, 0xf0, 0x42, 0x30, 0x36, 0x12, 0, 0xf7};
  UInt8 who[] = {0xf0, 0x7e, 0, 6, 2, 0x42, 0x36, 0, 0, 0, 0, 0, 0, 0, 0xf7};
  const UInt8 modeNow[] = {0xf0, 0x42, 0x30, 0x36, 0x42, 2, 0, 0, 4, 0xf7}, key[] = {0x90, 60, 64};
  NSData *identity = [NSData dataWithBytes:who length:sizeof(who)];
  who[2] = 2;
  NSData *third = [NSData dataWithBytes:who length:sizeof(who)], *mode = [NSData dataWithBytes:modeNow length:sizeof(modeNow)], *note = [NSData dataWithBytes:key length:sizeof(key)];
  __block NSString *said = nil;
  app.onTestDone = ^(BOOL ok, NSString *result) { said = result; };
  for (NSArray *c in @[@[@"Connection OK", identity, mode], @[@"channel 3", third], @[@"Data arrives from the keyboard", note], @[@"The keyboard did not answer"]]) {
   said = nil;
   @synchronized (arrived) { [arrived setLength:0]; }
   [app beginTest];
   for (NSUInteger i = 1; i < c.count; i++) {
    WaitFor(5, ^BOOL { @synchronized (arrived) { return arrived.length >= (i == 1 ? 6 : 13); } });
    Play(source, c[i]);
   }
   WaitFor(12, ^BOOL { return !app.sending; });
   BOOL same;
   @synchronized (arrived) { same = [arrived isEqualToData:[NSData dataWithBytes:ask length:sizeof(ask)]]; }
   Check(same && !app.linkTest && !app.inputPort && [said containsString:c[0]], [NSString stringWithFormat:@"connection test: %@", c[0]]);
  }

  // A restore: test, transfer, reading, comparison. The virtual keyboard answers every step.
  NSString *file = [NSTemporaryDirectory() stringByAppendingPathComponent:[NSUUID.UUID.UUIDString stringByAppendingString:@".syx"]];
  [memory writeToFile:file atomically:YES];
  NSMutableData *changed = [replies[5] mutableCopy];
  ((UInt8 *)changed.mutableBytes)[10] ^= 1;
  __block BOOL restored = NO;
  app.onRestoreDone = ^(BOOL ok, NSString *result) { restored = ok; said = result; };
  NSDictionary *plan = [app core:@[@"build-restore", file, all, @"1"]];
  Check([plan[@"messages"] count] == 6, @"a restore plan holds all six parts");
  // The first restore writes everything. The others write only drum kits, Multi and Global settings, to save time.
  NSString *few = [[@"" stringByPaddingToLength:200 withString:@"0" startingAtIndex:0] stringByAppendingString:@"111"];
  NSMutableData *fewParts = [replies[0] mutableCopy];
  for (int i = 3; i < 6; i++) [fewParts appendData:replies[i]];
  for (NSArray *c in @[@[@"matches the backup", identity, mode, good, replies[5]], @[@"Different: Global settings", identity, mode, good, changed], @[@"REFUSED", identity, mode, bad], @[@"Nothing was written"]]) {
   said = nil;
   restored = NO;
   @synchronized (arrived) { [arrived setLength:0]; }
   BOOL full = [c[0] hasPrefix:@"matches"];
   NSData *written = full ? memory : fewParts;
   NSString *bits = full ? all : few;
   [app beginRestore:file bits:bits plan:full ? plan : [app core:@[@"build-restore", file, few, @"1"]] pause:10];
   for (NSUInteger i = 1; i <= 2 && i < c.count; i++) {
    WaitFor(5, ^BOOL { @synchronized (arrived) { return arrived.length >= (i == 1 ? 6 : 13); } });
    Play(source, c[i]);
   }
   WaitFor(12, ^BOOL { return !app.linkTest; });
   if (c.count > 3) {
    NSData *status = c[3];
    for (NSUInteger sent = 0; sent < 6 && app.sending && !app.reading; sent++) {
     WaitFor(20, ^BOOL { return app.reading || !app.sending || app.waiting || app.driverDone; });
     Play(source, status);
     WaitFor(20, ^BOOL { return app.reading || !app.sending || app.index > sent; });
    }
    WaitFor(20, ^BOOL { return app.reading || !app.restoring; });
    BOOL same;
    @synchronized (arrived) { same = arrived.length >= 13 + written.length && [[arrived subdataWithRange:NSMakeRange(13, written.length)] isEqualToData:written]; }
    if (status == good) Check(same, full ? @"a restore sends exactly the backup" : @"a partial restore sends exactly the selected parts");
   }
   for (NSUInteger i = 0; i < 6 && app.reading; i++) {
    NSUInteger before = 13 + written.length;
    WaitFor(5, ^BOOL { @synchronized (arrived) { return arrived.length >= before + 7 * (i + 1); } });
    Play(source, i == 5 ? c[4] : replies[i]);
   }
   WaitFor(10, ^BOOL { return !app.restoring; });
   Check(!app.restoring && !app.sending && !app.inputPort && restored == full && [said containsString:c[0]], [NSString stringWithFormat:@"restore result: %@", said]);
   if (c.count == 1) @synchronized (arrived) { Check(arrived.length == 13, @"nothing is written when the keyboard does not answer"); }
  }
  [NSFileManager.defaultManager removeItemAtPath:file error:nil];

  MIDIEndpointDispose(destination);
  MIDIEndpointDispose(source);
  MIDIClientDispose(client);
 }
 return failures ? 1 : 0;
}
