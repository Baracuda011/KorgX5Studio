// Native AppKit frontend for the shared Go conversion core. macOS 12+.
#import <Cocoa/Cocoa.h>
#import <CoreMIDI/CoreMIDI.h>
#import <CommonCrypto/CommonDigest.h>

@class Studio;
@interface DropView : NSView
@property(nonatomic, copy) void (^dropped)(NSArray<NSURL *> *);
@end
@implementation DropView
- (instancetype)initWithFrame:(NSRect)r { if ((self=[super initWithFrame:r])) [self registerForDraggedTypes:@[NSPasteboardTypeFileURL]]; return self; }
- (NSDragOperation)draggingEntered:(id<NSDraggingInfo>)s { return NSDragOperationCopy; }
- (BOOL)performDragOperation:(id<NSDraggingInfo>)s {
 NSArray *urls=[[s draggingPasteboard] readObjectsForClasses:@[[NSURL class]] options:@{NSPasteboardURLReadingFileURLsOnlyKey:@YES}];
 if(!urls.count)return NO; if(self.dropped)self.dropped(urls);return YES;
}
@end

@interface Studio : NSObject <NSApplicationDelegate, NSWindowDelegate>
@property(nonatomic, strong) NSWindow *window;
@property(nonatomic, strong) NSStackView *layout;
@property(nonatomic, strong) NSTextView *activity;
@property(nonatomic, strong) NSPopUpButton *channel,*inputs,*outputs;
@property(nonatomic, strong) NSTextField *delay;
@property(nonatomic, strong) NSStepper *stepper;
@property(nonatomic, strong) NSButton *strict,*slow,*choose,*send,*receive,*backup,*test,*stop,*save,*refresh;
@property(nonatomic, strong) NSURL *lastExport,*logURL;
@property(nonatomic, strong) NSFileHandle *logFile;
@property(nonatomic, strong) NSArray<NSNumber *> *sources,*destinations;
@property MIDIClientRef client;
@property MIDIPortRef inputPort,outputPort;
@property MIDIEndpointRef inputSource,sendDestination;
@property(nonatomic, strong) NSArray<NSData *> *messages;
@property(nonatomic, strong) NSArray<NSNumber *> *ackCodes;
@property NSUInteger index,generation,sendPause,confirmed;
@property BOOL sending,receiving,stopping,inFlight,requireAck,driverDone,accepted,captureBad,captureUnsaved,captureStopping,slowSend;
@property UInt8 expected,ackChannel;
@property(nonatomic, strong) NSMutableData *partial,*capture;
@property(nonatomic, copy) NSString *captureProblems;
@property(nonatomic, strong) id<NSObject> awake;
// Reading the keyboard sends one request at a time and waits for its reply, like a confirmed send.
@property BOOL reading,readDone;
@property(nonatomic, strong) NSArray<NSDictionary *> *readItems;
@property(nonatomic, strong) NSMutableData *readReplies;
@property(nonatomic, copy) NSString *readHelp;
@property(nonatomic, copy) void (^onReadDone)(void); // replaces the selection window in tests
// Without strict confirmation the app still listens when an input is selected. Replies never change how the file is sent.
@property BOOL listening,waiting;
@property NSUInteger refused;
// The connection test only asks questions. Rules and texts are in connection.go.
@property BOOL linkTest,testHeard;
@property NSUInteger testWait;
@property(nonatomic, strong) NSMutableArray<NSData *> *testReplies;
@property(nonatomic, copy) void (^onTestDone)(BOOL ok,NSString *result); // replaces the alert in tests
- (void)sent:(NSUInteger)generation remaining:(UInt32)remaining;
- (void)processFiles:(NSArray<NSURL *> *)urls;
- (void)inputBytes:(NSData *)data;
- (void)disconnect;
- (void)update;
- (void)startSending:(NSArray<NSData *> *)messages ackCodes:(NSArray<NSNumber *> *)codes name:(NSString *)name delay:(NSInteger)delay;
- (void)sendNext;
- (void)sendPart:(NSData *)message offset:(NSUInteger)offset generation:(NSUInteger)generation;
- (void)finish:(NSString *)message;
- (void)advance;
- (void)handleAck:(NSData *)message;
- (void)handleReply:(NSData *)message;
- (void)readFailed:(NSString *)reason;
- (void)acceptRead;
- (void)handleTestReply:(NSData *)message;
- (void)handleLateReply:(NSData *)message;
- (void)showTest;
- (void)showBackup;
- (void)finishCapture;
@end

// Slow mode for cheap interfaces. Same values as slowPartBytes and slowPartPauseMS in core.go, which explains them.
enum { SlowPartBytes = 48, SlowPartPauseMS = 25 };

// Request memory must remain valid until CoreMIDI's completion callback.
typedef struct { MIDISysexSendRequest request; void *owner; NSUInteger generation; UInt8 *bytes; } SendContext;
static void Finished(MIDISysexSendRequest *r);
static NSString *Digest(NSData *data){unsigned char h[CC_SHA256_DIGEST_LENGTH];CC_SHA256(data.bytes,(CC_LONG)data.length,h);NSMutableString *s=[NSMutableString string];for(int i=0;i<CC_SHA256_DIGEST_LENGTH;i++)[s appendFormat:@"%02x",h[i]];return s;}

@implementation Studio
- (void)log:(NSString *)s {
 NSString *line=[NSString stringWithFormat:@"%@ %@\n",[NSDate date],s];
 if(self.activity){[self.activity.textStorage appendAttributedString:[[NSAttributedString alloc]initWithString:line]];[self.activity scrollRangeToVisible:NSMakeRange(self.activity.string.length,0)];}
 @try{[self.logFile writeData:[line dataUsingEncoding:NSUTF8StringEncoding]];[self.logFile synchronizeFile];}@catch(NSException *e){NSLog(@"Log failed: %@",e);self.logFile=nil;}
}
- (void)setupLog {
 NSURL *dir=[NSURL fileURLWithPath:[NSHomeDirectory() stringByAppendingPathComponent:@"Library/Logs/KorgX5Studio"] isDirectory:YES];
 NSError *error=nil;[[NSFileManager defaultManager]createDirectoryAtURL:dir withIntermediateDirectories:YES attributes:@{NSFilePosixPermissions:@0700} error:&error];
 if(error){[self log:error.localizedDescription];return;}
 self.logURL=[dir URLByAppendingPathComponent:[NSString stringWithFormat:@"Korg-X5-Studio-%@.log",NSUUID.UUID.UUIDString]];
 if(![[NSFileManager defaultManager]createFileAtPath:self.logURL.path contents:nil attributes:@{NSFilePosixPermissions:@0600}]){[self log:@"Cannot create diagnostic file"];return;}
 self.logFile=[NSFileHandle fileHandleForWritingToURL:self.logURL error:&error];if(error)[self log:error.localizedDescription];
}
- (void)alert:(NSString *)s {NSAlert *a=[NSAlert new];a.messageText=s;[a runModal];}
- (BOOL)confirm:(NSString *)s {NSAlert *a=[NSAlert new];a.messageText=s;a.informativeText=@"Back up the keyboard first. Existing sounds may be overwritten.";[a addButtonWithTitle:@"Continue"];[a addButtonWithTitle:@"Cancel"];return [a runModal]==NSAlertFirstButtonReturn;}
// Cancel is the default button, so Return never discards or replaces a backup.
- (BOOL)confirmRisk:(NSString *)s info:(NSString *)info action:(NSString *)action {
 NSAlert *a=[NSAlert new];a.messageText=s;a.informativeText=info;
 [a addButtonWithTitle:@"Cancel"];[a addButtonWithTitle:action];
 return [a runModal]==NSAlertSecondButtonReturn;
}
- (BOOL)confirmDiscard:(NSString *)s {return [self confirmRisk:s info:@"The received SysEx data has not been saved and will be lost." action:@"Discard"];}
- (NSButton *)button:(NSString *)s action:(SEL)a {return [NSButton buttonWithTitle:s target:self action:a];}
- (void)row:(NSArray<NSView *> *)views {NSStackView *r=[NSStackView stackViewWithViews:views];r.orientation=NSUserInterfaceLayoutOrientationHorizontal;r.alignment=NSLayoutAttributeCenterY;r.spacing=8;[self.layout addArrangedSubview:r];}
- (void)applicationDidFinishLaunching:(NSNotification *)n {
 self.window=[[NSWindow alloc]initWithContentRect:NSMakeRect(0,0,730,700) styleMask:NSWindowStyleMaskTitled|NSWindowStyleMaskClosable|NSWindowStyleMaskMiniaturizable|NSWindowStyleMaskResizable backing:NSBackingStoreBuffered defer:NO];self.window.title=@"Korg X5 Studio — macOS preview";self.window.delegate=self;
 DropView *root=[[DropView alloc]initWithFrame:self.window.contentView.bounds];self.window.contentView=root;__weak Studio *weakSelf=self;root.dropped=^(NSArray *urls){[weakSelf processFiles:urls];};
 self.layout=[NSStackView new];self.layout.orientation=NSUserInterfaceLayoutOrientationVertical;self.layout.alignment=NSLayoutAttributeLeading;self.layout.spacing=12;self.layout.translatesAutoresizingMaskIntoConstraints=NO;[root addSubview:self.layout];
 [NSLayoutConstraint activateConstraints:@[[self.layout.leadingAnchor constraintEqualToAnchor:root.leadingAnchor constant:20],[self.layout.trailingAnchor constraintEqualToAnchor:root.trailingAnchor constant:-20],[self.layout.topAnchor constraintEqualToAnchor:root.topAnchor constant:20],[self.layout.bottomAnchor constraintEqualToAnchor:root.bottomAnchor constant:-20]]];
 NSTextField *title=[NSTextField labelWithString:@"Korg X5 Studio | Offline converter + SysEx transfer"];title.font=[NSFont boldSystemFontOfSize:17];[self.layout addArrangedSubview:title];
 self.choose=[self button:@"Select X5 / 05R…" action:@selector(chooseFiles:)];self.channel=[NSPopUpButton new];for(int i=1;i<=16;i++)[self.channel addItemWithTitle:[NSString stringWithFormat:@"%d",i]];
 [self row:@[self.choose,[NSTextField labelWithString:@"MIDI channel"],self.channel]];[self.layout addArrangedSubview:[NSTextField labelWithString:@"Drop X5 / 05R files here. Review each bank before export."]];
 self.inputs=[NSPopUpButton new];self.outputs=[NSPopUpButton new];self.refresh=[self button:@"Refresh ports" action:@selector(refreshPorts:)];
 [self row:@[[NSTextField labelWithString:@"MIDI output"],self.outputs,self.refresh]];self.test=[self button:@"Test connection" action:@selector(startTest:)];[self row:@[[NSTextField labelWithString:@"MIDI input"],self.inputs,self.test]];
 self.delay=[NSTextField textFieldWithString:@"250"];[self.delay.widthAnchor constraintEqualToConstant:100].active=YES;self.stepper=[NSStepper new];self.stepper.minValue=10;self.stepper.maxValue=60000;self.stepper.increment=10;self.stepper.integerValue=250;self.stepper.target=self;self.stepper.action=@selector(step:);self.delay.target=self;self.delay.action=@selector(delayEdited:);
 [self row:@[[NSTextField labelWithString:@"Transfer Delay"],self.delay,self.stepper,[NSTextField labelWithString:@"ms (10–60000)"]]];
 self.strict=[NSButton checkboxWithTitle:@"Require Korg processing confirmation (both MIDI cables)" target:nil action:nil];self.strict.state=NSControlStateValueOff;[self.layout addArrangedSubview:self.strict];
 self.slow=[NSButton checkboxWithTitle:@"Slow mode for cheap MIDI cables" target:nil action:nil];self.slow.state=NSControlStateValueOff;[self.layout addArrangedSubview:self.slow];
 self.send=[self button:@"Send SYX file…" action:@selector(sendFile:)];self.backup=[self button:@"Back up keyboard…" action:@selector(startBackup:)];self.receive=[self button:@"Start receiving" action:@selector(startReceive:)];self.stop=[self button:@"Stop transfer" action:@selector(stopTransfer:)];self.save=[self button:@"Save received SYX…" action:@selector(saveCapture:)];
 [self row:@[self.send,self.backup,self.stop]];[self row:@[self.receive,self.save,[self button:@"Open log folder" action:@selector(openLogs:)]]];
 [self.layout addArrangedSubview:[NSTextField labelWithString:@"Activity / results"]];NSScrollView *scroll=[NSScrollView new];scroll.hasVerticalScroller=YES;scroll.borderType=NSBezelBorder;self.activity=[NSTextView new];self.activity.editable=NO;self.activity.font=[NSFont monospacedSystemFontOfSize:11 weight:NSFontWeightRegular];self.activity.verticallyResizable=YES;self.activity.autoresizingMask=NSViewWidthSizable;scroll.documentView=self.activity;[self.layout addArrangedSubview:scroll];[scroll.widthAnchor constraintEqualToAnchor:self.layout.widthAnchor].active=YES;[scroll.heightAnchor constraintGreaterThanOrEqualToConstant:150].active=YES;[scroll setContentHuggingPriority:NSLayoutPriorityDefaultLow forOrientation:NSLayoutConstraintOrientationVertical];
 [self setupLog];[self log:[NSString stringWithFormat:@"Korg X5 Studio %@ | macOS %@",[NSBundle.mainBundle objectForInfoDictionaryKey:@"CFBundleShortVersionString"],NSProcessInfo.processInfo.operatingSystemVersionString]];
 MIDIClientRef client=0;OSStatus e=MIDIClientCreate(CFSTR("Korg X5 Studio"),NULL,NULL,&client);self.client=client;if(e)[self log:[NSString stringWithFormat:@"MIDIClientCreate: %d",(int)e]];
 MIDIPortRef port=0;if(client&&(e=MIDIOutputPortCreate(client,CFSTR("Korg output"),&port)))[self log:[NSString stringWithFormat:@"MIDIOutputPortCreate: %d",(int)e]];self.outputPort=port;
 self.partial=[NSMutableData data];self.capture=[NSMutableData data];[self refreshPorts:nil];[self.window center];[self.window makeKeyAndOrderFront:nil];[NSApp activateIgnoringOtherApps:YES];
}
- (BOOL)applicationShouldTerminateAfterLastWindowClosed:(NSApplication *)s {return YES;}
// Same rules as Windows: no closing during a transfer, and ask before losing an unsaved capture.
- (BOOL)mayClose {
 if(self.inFlight){[self alert:@"A SysEx message is in flight. Wait for CoreMIDI to finish before closing."];return NO;}
 if(self.sending||self.receiving){[self alert:@"Stop the current transfer before closing."];return NO;}
 if(self.captureUnsaved&&![self confirmDiscard:@"Close without saving the received SysEx data?"])return NO;
 self.captureUnsaved=NO; // Closing the window also terminates the app; do not ask twice.
 return YES;
}
- (BOOL)windowShouldClose:(NSWindow *)w {return [self mayClose];}
- (NSApplicationTerminateReply)applicationShouldTerminate:(NSApplication *)s {return [self mayClose]?NSTerminateNow:NSTerminateCancel;}
- (void)applicationWillTerminate:(NSNotification *)n {[self disconnect];if(self.client)MIDIClientDispose(self.client);[self.logFile closeFile];}
- (void)openLogs:(id)s {if(self.logURL)[[NSWorkspace sharedWorkspace]openURL:[self.logURL URLByDeletingLastPathComponent]];}
- (void)delayEdited:(id)s {NSInteger v=self.delay.integerValue;if(v>=10&&v<=60000)self.stepper.integerValue=v;}
- (void)step:(id)s {self.delay.integerValue=self.stepper.integerValue;}
- (NSInteger)validDelay {NSString *s=self.delay.stringValue;NSCharacterSet *bad=[[NSCharacterSet decimalDigitCharacterSet]invertedSet];if(!s.length||[s rangeOfCharacterFromSet:bad].location!=NSNotFound||self.delay.integerValue<10||self.delay.integerValue>60000)return -1;return self.delay.integerValue;}
- (NSDictionary *)core:(NSArray<NSString *> *)args {
 NSURL *tool=[[NSBundle mainBundle].bundleURL URLByAppendingPathComponent:@"Contents/MacOS/korg-core"];NSTask *task=[NSTask new];task.executableURL=tool;task.arguments=args;NSPipe *p=[NSPipe pipe];task.standardOutput=p;task.standardError=[NSFileHandle fileHandleWithNullDevice];NSError *e=nil;if(![task launchAndReturnError:&e])return @{@"error":e.localizedDescription?:@"Cannot start shared core"};NSData *d=[p.fileHandleForReading readDataToEndOfFile];[task waitUntilExit];id r=[NSJSONSerialization JSONObjectWithData:d options:0 error:&e];if(task.terminationStatus||![r isKindOfClass:NSDictionary.class])return @{@"error":e.localizedDescription?:@"Shared core failed"};return r;
}
// Hands received data to the shared core through a temporary file.
- (NSDictionary *)core:(NSString *)command data:(NSData *)data more:(NSArray<NSString *> *)more {
 NSURL *file=[[NSURL fileURLWithPath:NSTemporaryDirectory() isDirectory:YES] URLByAppendingPathComponent:[NSUUID.UUID.UUIDString stringByAppendingString:@".syx"]];
 NSError *e=nil;NSDictionary *r=[data writeToURL:file options:NSDataWritingWithoutOverwriting error:&e]?[self core:[@[command,file.path] arrayByAddingObjectsFromArray:more]]:@{@"error":e.localizedDescription?:@"Cannot write a temporary file"};
 [[NSFileManager defaultManager]removeItemAtURL:file error:nil];return r;
}
- (void)chooseFiles:(id)s {NSOpenPanel *p=[NSOpenPanel openPanel];p.allowsMultipleSelection=YES;p.canChooseDirectories=NO;p.allowedFileTypes=@[@"x5",@"05r"];if([p runModal]==NSModalResponseOK)[self processFiles:p.URLs];}
- (void)processFiles:(NSArray<NSURL *> *)urls {
 if(self.sending||self.receiving){[self log:@"Stop MIDI activity before converting."];return;}
 for(NSURL *url in urls){@autoreleasepool{NSDictionary *data=[self core:@[@"inspect",url.path]];if(data[@"error"]){[self log:[NSString stringWithFormat:@"%@ — %@",url.lastPathComponent,data[@"error"]]];continue;}
 NSString *bits=nil;NSModalResponse result=[self review:url.lastPathComponent info:@"Select programs, combinations and drum kits. Original slots are preserved. Combinations can depend on programs and drums." data:data extras:@[] buttons:@[@"Convert selected",@"Skip file",@"Cancel batch"] bits:&bits];
 if(result==NSAlertThirdButtonReturn)break;if(result!=NSAlertFirstButtonReturn)continue;
 NSDictionary *out=[self core:@[@"convert",url.path,self.channel.titleOfSelectedItem,bits]];if(out[@"error"]){[self log:out[@"error"]];continue;}self.lastExport=[NSURL fileURLWithPath:out[@"path"]];[self log:[NSString stringWithFormat:@"Converted %@ → %@ (%@ bytes)",url.lastPathComponent,self.lastExport.path,out[@"bytes"]]];
 }}
}
// One checkbox per sound, then the extras. The bits follow the same order.
- (NSModalResponse)review:(NSString *)title info:(NSString *)info data:(NSDictionary *)data extras:(NSArray<NSString *> *)extras buttons:(NSArray<NSString *> *)buttons bits:(NSString **)selected {
 NSAlert *a=[NSAlert new];a.messageText=title;a.informativeText=info;for(NSString *b in buttons)[a addButtonWithTitle:b];
 int rows=201+(int)extras.count;
 NSView *access=[[NSView alloc]initWithFrame:NSMakeRect(0,0,480,350)];NSScrollView *scroll=[[NSScrollView alloc]initWithFrame:NSMakeRect(0,0,480,310)];scroll.hasVerticalScroller=YES;NSView *doc=[[NSView alloc]initWithFrame:NSMakeRect(0,0,460,rows*24+45)];NSMutableArray<NSButton *> *checks=[NSMutableArray array];
 for(int i=0;i<rows;i++){NSString *name=i>200?extras[i-201]:i<100?[NSString stringWithFormat:@"Program A%02d — %@",i,data[@"programs"][i]]:i<200?[NSString stringWithFormat:@"Combination %02d — %@",i-100,data[@"combinations"][i-100]]:@"Drum kits 1 + 2";NSButton *b=[NSButton checkboxWithTitle:name target:nil action:nil];b.frame=NSMakeRect(8,doc.frame.size.height-30-i*24,440,22);b.state=NSControlStateValueOn;[doc addSubview:b];[checks addObject:b];}
 scroll.documentView=doc;[scroll.contentView scrollToPoint:NSMakePoint(0,doc.frame.size.height-310)];[scroll reflectScrolledClipView:scroll.contentView];[access addSubview:scroll];
 // Select/clear buttons use the checkboxes as represented objects via a retained alert helper.
 NSButton *all=[NSButton buttonWithTitle:@"Select all" target:self action:@selector(selectAllReview:)];all.frame=NSMakeRect(0,315,120,30);all.identifier=@"all";NSButton *none=[NSButton buttonWithTitle:@"Clear all" target:self action:@selector(selectAllReview:)];none.frame=NSMakeRect(125,315,120,30);none.identifier=@"none";[access addSubview:all];[access addSubview:none];a.accessoryView=access;
 NSModalResponse result=[a runModal];
 NSMutableString *bits=[NSMutableString string];for(NSButton *b in checks)[bits appendString:b.state==NSControlStateValueOn?@"1":@"0"];*selected=bits;
 return result;
}
- (void)selectAllReview:(NSButton *)sender {for(NSView *v in sender.superview.subviews)if([v isKindOfClass:NSScrollView.class])for(NSView *item in ((NSScrollView *)v).documentView.subviews)if([item isKindOfClass:NSButton.class])((NSButton *)item).state=[sender.identifier isEqualToString:@"all"]?NSControlStateValueOn:NSControlStateValueOff;}
- (NSString *)name:(MIDIEndpointRef)e {CFStringRef name=NULL;OSStatus r=MIDIObjectGetStringProperty(e,kMIDIPropertyDisplayName,&name);if(r||!name)return [NSString stringWithFormat:@"Endpoint %u",e];return CFBridgingRelease(name);}
// The driver tells whether an interface uses the software of its maker or the driver built into macOS.
- (NSString *)driver:(MIDIEndpointRef)e {CFStringRef name=NULL;OSStatus r=MIDIObjectGetStringProperty(e,kMIDIPropertyDriverOwner,&name);if(r||!name)return @"unknown";return CFBridgingRelease(name);}
- (void)refreshPorts:(id)s {if(self.sending||self.receiving)return;NSMutableArray *in=[NSMutableArray array];NSMutableArray<NSNumber *> *out=[NSMutableArray array];[self.inputs removeAllItems];[self.outputs removeAllItems];for(ItemCount i=0;i<MIDIGetNumberOfSources();i++){MIDIEndpointRef e=MIDIGetSource(i);if(e){[in addObject:@(e)];[self.inputs addItemWithTitle:[NSString stringWithFormat:@"%@ [%lu]",[self name:e],(unsigned long)i]];}}for(ItemCount i=0;i<MIDIGetNumberOfDestinations();i++){MIDIEndpointRef e=MIDIGetDestination(i);if(e){[out addObject:@(e)];[self.outputs addItemWithTitle:[NSString stringWithFormat:@"%@ [%lu]",[self name:e],(unsigned long)i]];}}self.sources=in;self.destinations=out;[self log:[NSString stringWithFormat:@"MIDI sources=%@ destinations=%@",self.inputs.itemTitles,self.outputs.itemTitles]];for(NSUInteger i=0;i<out.count;i++)[self log:[NSString stringWithFormat:@"Driver of %@: %@",[self.outputs itemTitleAtIndex:i],[self driver:out[i].unsignedIntValue]]];[self update];}
- (void)update {BOOL idle=!self.sending&&!self.receiving;
 // macOS slows the timers of apps in the background and can put the Mac to sleep. Neither may happen during a transfer.
 if(!idle&&!self.awake)self.awake=[NSProcessInfo.processInfo beginActivityWithOptions:NSActivityUserInitiated|NSActivityLatencyCritical reason:@"MIDI transfer"];
 else if(idle&&self.awake){[NSProcessInfo.processInfo endActivity:self.awake];self.awake=nil;}
 self.slow.enabled=idle;self.choose.enabled=idle;self.refresh.enabled=idle;self.inputs.enabled=idle;self.outputs.enabled=idle;self.delay.enabled=idle;self.stepper.enabled=idle;self.strict.enabled=idle;self.send.enabled=idle&&self.destinations.count>0&&self.client;self.receive.enabled=idle&&self.sources.count>0&&self.client;self.backup.enabled=self.send.enabled&&self.receive.enabled;self.test.enabled=self.backup.enabled;self.stop.enabled=!idle&&!self.captureStopping;self.save.enabled=idle&&!self.captureBad&&self.capture.length>0;}
- (BOOL)connectInput {if(self.inputs.indexOfSelectedItem<0||self.inputs.indexOfSelectedItem>=self.sources.count)return NO;MIDIEndpointRef src=self.sources[self.inputs.indexOfSelectedItem].unsignedIntValue;MIDIPortRef port=0;__weak Studio *weakSelf=self;NSUInteger generation=self.generation;
 OSStatus r=MIDIInputPortCreateWithBlock(self.client,CFSTR("Korg input"),&port,^(const MIDIPacketList *list,void *ref){NSMutableData *bytes=[NSMutableData data];const MIDIPacket *packet=&list->packet[0];for(UInt32 i=0;i<list->numPackets;i++){[bytes appendBytes:packet->data length:packet->length];packet=MIDIPacketNext(packet);}dispatch_async(dispatch_get_main_queue(),^{Studio *s=weakSelf;if(s&&s.generation==generation)[s inputBytes:bytes];});});
 if(!r)r=MIDIPortConnectSource(port,src,NULL);if(r){if(port)MIDIPortDispose(port);[self log:[NSString stringWithFormat:@"CoreMIDI input open failed: %d",(int)r]];return NO;}self.inputPort=port;self.inputSource=src;return YES;}
- (void)disconnect {if(self.inputPort){MIDIPortDisconnectSource(self.inputPort,self.inputSource);MIDIPortDispose(self.inputPort);self.inputPort=0;self.inputSource=0;}}
- (void)startReceive:(id)sender {if(self.sending||self.receiving)return;if(self.captureUnsaved&&![self confirmDiscard:@"Discard the previous unsaved capture and start a new one?"])return;self.captureUnsaved=NO;self.generation++;[self.partial setLength:0];[self.capture setLength:0];self.captureProblems=nil;self.captureBad=NO;self.receiving=YES;if(![self connectInput]){self.receiving=NO;[self alert:@"Cannot open MIDI input"];return;}[self log:@"Receiving: trigger the keyboard's data dump, wait for completion, then Stop."];[self update];}
- (void)inputBytes:(NSData *)data {if(data.length)self.testHeard=YES;const UInt8 *b=data.bytes;for(NSUInteger i=0;i<data.length;i++){UInt8 x=b[i];if(x>=0xf8)continue;if(x==0xf0){if(self.partial.length&&self.receiving)self.captureBad=YES;[self.partial setLength:0];[self.partial appendBytes:&x length:1];continue;}if(!self.partial.length)continue;if(x==0xf7){[self.partial appendBytes:&x length:1];NSData *m=[self.partial copy];[self.partial setLength:0];if(m.length<3){if(self.receiving)self.captureBad=YES;continue;}if(self.receiving){if(self.capture.length+m.length>16*1024*1024){self.captureBad=YES;[self stopTransfer:nil];return;}[self.capture appendData:m];[self log:[NSString stringWithFormat:@"Received %lu bytes SHA256 %@",(unsigned long)m.length,Digest(m)]];}else if(self.sending)[self handleAck:m];continue;}if(x>=0x80||self.partial.length>=16*1024*1024){if(self.receiving)self.captureBad=YES;[self.partial setLength:0];continue;}[self.partial appendBytes:&x length:1];}}
- (void)saveCapture:(id)s {if(self.receiving||self.sending||self.captureBad||!self.capture.length)return;
 if(self.captureProblems.length&&![self confirmRisk:@"This capture is damaged or incomplete. Save it anyway?" info:[self.captureProblems stringByAppendingString:@". It is not a safe backup."] action:@"Save anyway"])return;
 NSSavePanel *p=[NSSavePanel savePanel];p.nameFieldStringValue=@"Korg-backup.syx";p.allowedFileTypes=@[@"syx"];if([p runModal]==NSModalResponseOK){NSError *e=nil;if([self.capture writeToURL:p.URL options:NSDataWritingWithoutOverwriting error:&e]){self.captureUnsaved=NO;[self log:[NSString stringWithFormat:@"Saved capture %@",p.URL.path]];}else [self alert:e.localizedDescription];}}
// Strict mode must never send a message whose processing cannot be confirmed. Checked before anything is sent, as on Windows.
- (BOOL)strictModeAllows:(NSArray<NSNumber *> *)codes {
 for(NSUInteger i=0;i<codes.count;i++)if(!codes[i].unsignedCharValue){
  [self alert:[NSString stringWithFormat:@"Message %lu does not have a documented Korg processing confirmation. To send unchanged without verification, explicitly uncheck the confirmation option.",(unsigned long)i+1]];
  return NO;
 }
 return YES;
}
- (void)sendFile:(id)s {if(self.sending||self.receiving)return;NSInteger delay=[self validDelay];if(delay<0){[self alert:@"Enter a whole number from 10 to 60000 ms."];return;}NSOpenPanel *p=[NSOpenPanel openPanel];p.canChooseDirectories=NO;p.allowedFileTypes=@[@"syx"];if(self.lastExport){p.directoryURL=[self.lastExport URLByDeletingLastPathComponent];}if([p runModal]!=NSModalResponseOK)return;NSDictionary *r=[self core:@[@"split",p.URL.path]];if(r[@"error"]){[self alert:r[@"error"]];return;}if(self.strict.state==NSControlStateValueOn&&![self strictModeAllows:r[@"ackCodes"]])return;NSString *warning=[r[@"problems"] count]?[NSString stringWithFormat:@"\n\nWARNING: this file looks damaged or incomplete. %@.",[r[@"problems"] componentsJoinedByString:@"; "]]:@"";if(![self confirm:[NSString stringWithFormat:@"Send %@ (%@ bytes)?%@",p.URL.lastPathComponent,r[@"bytes"],warning]])return;
 NSMutableArray *ms=[NSMutableArray array];for(NSString *encoded in r[@"messages"]){NSData *d=[[NSData alloc]initWithBase64EncodedString:encoded options:0];if(!d){[self alert:@"Invalid core response"];return;}[ms addObject:d];}if(!ms.count)return;[self startSending:ms ackCodes:r[@"ackCodes"] name:p.URL.path delay:delay];}
// Starts a transfer that the user has already confirmed.
- (void)startSending:(NSArray<NSData *> *)ms ackCodes:(NSArray<NSNumber *> *)codes name:(NSString *)name delay:(NSInteger)delay {
 if(self.outputs.indexOfSelectedItem<0||self.outputs.indexOfSelectedItem>=self.destinations.count)return;self.sendDestination=self.destinations[self.outputs.indexOfSelectedItem].unsignedIntValue;self.messages=ms;self.ackCodes=codes;self.index=0;self.confirmed=0;self.refused=0;self.waiting=NO;self.sendPause=delay;self.stopping=NO;self.sending=YES;self.generation++;self.requireAck=self.reading||self.linkTest||self.strict.state==NSControlStateValueOn;self.slowSend=self.slow.state==NSControlStateValueOn;[self.partial setLength:0];self.listening=self.inputs.indexOfSelectedItem>=0&&[self connectInput];if(self.requireAck&&!self.listening){[self finish:@"Cannot open confirmation input; no data sent."];return;}[self log:[NSString stringWithFormat:@"Send %@, %lu messages; output=%@ delay=%ldms strict=%d slow=%d listening=%d",name,(unsigned long)ms.count,self.outputs.titleOfSelectedItem,(long)delay,self.requireAck,self.slowSend,self.listening]];if(self.linkTest)[self log:@"Testing the connection. Press a few keys on the keyboard now..."];if(self.slowSend)[self log:@"Slow mode: a full bank file takes up to a minute."];[self update];[self sendNext];}
- (void)sendNext {if(!self.sending||self.stopping){[self finish:@"Stopped. Partial data may have reached the instrument."];return;}if(self.index>=self.messages.count){if(self.reading){self.readDone=YES;[self finish:@"Reading finished. Nothing was changed on the keyboard."];return;}if(self.linkTest){self.readDone=YES;[self finish:@"Test finished."];return;}[self finishSend];return;}NSData *m=self.messages[self.index];const UInt8 *b=m.bytes;self.expected=self.requireAck?self.ackCodes[self.index].unsignedCharValue:0;self.ackChannel=self.expected?b[2]:0;self.driverDone=NO;self.accepted=NO;[self log:[NSString stringWithFormat:@"Sending %lu/%lu, %lu bytes SHA256 %@",(unsigned long)self.index+1,(unsigned long)self.messages.count,(unsigned long)m.length,Digest(m)]];
 if(self.slowSend&&m.length>SlowPartBytes){self.inFlight=YES;[self sendPart:m offset:0 generation:self.generation];return;}
 SendContext *c=calloc(1,sizeof(*c));if(c)c->bytes=malloc(m.length);if(!c||!c->bytes){if(c)free(c);[self finish:@"Memory allocation failed"];return;}memcpy(c->bytes,m.bytes,m.length);c->owner=(__bridge_retained void *)self;c->generation=self.generation;c->request.destination=self.sendDestination;c->request.data=c->bytes;c->request.bytesToSend=(UInt32)m.length;c->request.complete=false;c->request.completionProc=Finished;c->request.completionRefCon=c;self.inFlight=YES;OSStatus r=MIDISendSysex(&c->request);if(r){self.inFlight=NO;CFBridgingRelease(c->owner);free(c->bytes);free(c);[self finish:[NSString stringWithFormat:@"MIDISendSysex error %d; partial data may have reached instrument",(int)r]];}}
// Slow mode: hands one small part of a message to CoreMIDI, then waits. Like a normal send, a started message is always finished.
- (void)sendPart:(NSData *)m offset:(NSUInteger)offset generation:(NSUInteger)generation {
 NSUInteger n=MIN((NSUInteger)SlowPartBytes,m.length-offset);
 MIDIPacketList list;MIDIPacket *packet=MIDIPacketListInit(&list);
 packet=MIDIPacketListAdd(&list,sizeof(list),packet,0,n,(const Byte *)m.bytes+offset);
 OSStatus r=packet?MIDISend(self.outputPort,self.sendDestination,&list):kMIDIMessageSendErr;
 if(r){self.inFlight=NO;[self finish:[NSString stringWithFormat:@"MIDISend error %d; partial data may have reached instrument",(int)r]];return;}
 dispatch_after(dispatch_time(DISPATCH_TIME_NOW,SlowPartPauseMS*NSEC_PER_MSEC),dispatch_get_main_queue(),^{
  if(offset+n<m.length)[self sendPart:m offset:offset+n generation:generation];
  else [self sent:generation remaining:0];
 });
}
- (void)sent:(NSUInteger)generation remaining:(UInt32)remaining {self.inFlight=NO;if(!self.sending||generation!=self.generation)return;if(self.stopping||remaining){[self finish:@"Stopped or incomplete CoreMIDI transfer; verify instrument."];return;}self.driverDone=YES;[self log:@"CoreMIDI completed message."];if(self.expected&&!self.accepted){NSUInteger i=self.index;int64_t wait=self.linkTest?(int64_t)self.testWait*NSEC_PER_MSEC:15*NSEC_PER_SEC;dispatch_after(dispatch_time(DISPATCH_TIME_NOW,wait),dispatch_get_main_queue(),^{if(self.sending&&self.generation==generation&&self.index==i&&!self.accepted){if(self.linkTest)[self acceptRead];else if(self.reading){if(i==0)[self log:self.readHelp];[self readFailed:@"no answer within 15 seconds"];}else [self finish:@"The keyboard did not answer within 15 seconds. Remaining messages not sent. Use Test connection to find the reason."];}});return;}[self advance];}
- (void)handleAck:(NSData *)m {if(self.reading){[self handleReply:m];return;}if(self.linkTest){[self handleTestReply:m];return;}if(!self.requireAck){[self handleLateReply:m];return;}const UInt8 *b=m.bytes;if(!self.expected||m.length!=6||b[0]!=0xf0||b[1]!=0x42||b[2]!=self.ackChannel||b[3]!=0x36||b[5]!=0xf7)return;if(b[4]==0x24||b[4]==0x26||b[4]==0x22){self.stopping=YES;[self log:[NSString stringWithFormat:@"Korg error %02X",b[4]]];if(!self.inFlight)[self finish:@"Korg rejected a message."];return;}if(b[4]==self.expected&&!self.accepted){self.accepted=YES;self.confirmed++;[self log:@"Korg processing confirmed."];if(self.driverDone)[self advance];}}
- (void)advance {self.index++;NSUInteger generation=self.generation;dispatch_after(dispatch_time(DISPATCH_TIME_NOW,(int64_t)self.sendPause*NSEC_PER_MSEC),dispatch_get_main_queue(),^{if(self.sending&&self.generation==generation)[self sendNext];});}
// Everything is sent. Replies can still arrive for a moment, then the result says what is known.
- (NSUInteger)expectedReplies {NSUInteger n=0;for(NSNumber *code in self.ackCodes)if(code.unsignedCharValue)n++;return n;}
- (void)finishSend {
 NSUInteger expected=[self expectedReplies],generation=self.generation;
 if(self.requireAck){[self finish:[NSString stringWithFormat:@"Finished: the keyboard confirmed %lu of %lu messages.",(unsigned long)self.confirmed,(unsigned long)self.messages.count]];return;}
 if(self.listening&&!self.waiting&&self.confirmed+self.refused<expected){
  self.waiting=YES;[self log:@"Everything is sent. Waiting for the keyboard's answer..."];
  dispatch_after(dispatch_time(DISPATCH_TIME_NOW,5*NSEC_PER_SEC),dispatch_get_main_queue(),^{if(self.sending&&self.generation==generation)[self finishSend];});
  return;
 }
 NSDictionary *r=[self core:@[@"send-result",self.listening?@"1":@"0",@(expected).stringValue,@(self.confirmed).stringValue,@(self.refused).stringValue]];
 [self finish:[NSString stringWithFormat:@"Finished: all messages sent by CoreMIDI. %@",r[@"result"]?:@"Verify the sounds on the keyboard."]];
}
// Counts the answers to a file that is sent without waiting for them. Same codes as replyStatus in connection.go.
- (void)handleLateReply:(NSData *)m {
 const UInt8 *b=m.bytes;
 if(self.stopping||m.length!=6||b[1]!=0x42||(b[2]&0xf0)!=0x30||b[3]!=0x36)return;
 if(b[4]==0x22||b[4]==0x24||b[4]==0x26){self.refused++;[self log:[NSString stringWithFormat:@"The keyboard refused a message (0x%02X).",b[4]]];}
 else if(b[4]==0x21||b[4]==0x23){self.confirmed++;[self log:[NSString stringWithFormat:@"The keyboard confirmed a message (0x%02X).",b[4]]];}
 else return;
 if(self.waiting&&self.confirmed+self.refused>=[self expectedReplies])[self finishSend];
}
- (void)startTest:(id)sender {
 if(self.sending||self.receiving)return;
 if(self.outputs.indexOfSelectedItem<0||self.inputs.indexOfSelectedItem<0){[self alert:@"Select the MIDI output and the MIDI input that are connected to the keyboard."];return;}
 [self beginTest];
}
- (void)beginTest {
 NSDictionary *r=[self core:@[@"test-requests",self.channel.titleOfSelectedItem]];if(r[@"error"]){[self alert:r[@"error"]];return;}
 NSMutableArray *messages=[NSMutableArray array];
 for(NSString *encoded in r[@"messages"]){NSData *d=[[NSData alloc]initWithBase64EncodedString:encoded options:0];if(!d){[self alert:@"Invalid core response"];return;}[messages addObject:d];}
 self.testWait=[r[@"wait"] unsignedIntegerValue];self.testReplies=[NSMutableArray arrayWithObjects:[NSData data],[NSData data],nil];
 self.linkTest=YES;self.testHeard=NO;self.readDone=NO;
 [self startSending:messages ackCodes:@[@0xff,@0xff] name:@"connection test" delay:250]; // any code: handleTestReply decides
 if(!self.sending)self.linkTest=NO;
}
// Same rule as isTestReply in connection.go: a device identity, then a Korg mode.
- (void)handleTestReply:(NSData *)m {
 const UInt8 *b=m.bytes;
 if(self.stopping||!self.expected||self.accepted||self.index>1||m.length<6)return;
 if(self.index==0?(b[1]!=0x7e||b[3]!=6||b[4]!=2):(b[1]!=0x42||(b[2]&0xf0)!=0x30||b[3]!=0x36||b[4]!=0x42))return;
 self.testReplies[self.index]=m;[self acceptRead];
}
- (void)showTest {
 NSMutableArray *args=[NSMutableArray arrayWithObjects:@"test-result",self.channel.titleOfSelectedItem,self.testHeard?@"1":@"0",nil];
 for(NSData *m in self.testReplies){NSMutableString *hex=[NSMutableString string];const UInt8 *b=m.bytes;for(NSUInteger i=0;i<m.length;i++)[hex appendFormat:@"%02x",b[i]];[args addObject:hex];}
 NSDictionary *r=[self core:args];NSString *result=r[@"result"]?:r[@"error"];BOOL ok=[r[@"ok"] boolValue];
 [self log:result];[self log:[NSString stringWithFormat:@"Driver of %@: %@",self.outputs.titleOfSelectedItem,[self driver:self.sendDestination]]];
 if(self.onTestDone)self.onTestDone(ok,result);
 else {NSAlert *a=[NSAlert new];a.messageText=ok?@"Connection OK":@"Connection problem";a.informativeText=result;[a runModal];}
}
- (void)finish:(NSString *)message {if(self.inFlight){self.stopping=YES;return;}self.sending=NO;self.stopping=NO;self.waiting=NO;self.generation++;[self disconnect];[self log:message];[self update];
 if(self.linkTest){self.linkTest=NO;if(self.readDone)[self showTest];return;}
 if(!self.reading)return;
 self.reading=NO;
 if(!self.readDone)[self log:@"No backup was made. Nothing was changed on the keyboard."];
 else if(self.onReadDone)self.onReadDone();
 else [self showBackup];
}
- (void)startBackup:(id)sender {
 if(self.sending||self.receiving)return;
 if(self.outputs.indexOfSelectedItem<0||self.inputs.indexOfSelectedItem<0){[self alert:@"Select the MIDI output and the MIDI input that are connected to the keyboard."];return;}
 if(self.captureUnsaved&&![self confirmDiscard:@"Discard the previous unsaved capture and start a new one?"])return;
 NSAlert *a=[NSAlert new];a.messageText=@"Read the whole memory of the keyboard?";
 a.informativeText=[NSString stringWithFormat:@"Output: %@\nInput: %@\nMIDI channel: %@ (must match the global channel of the keyboard)\n\nThe app asks for programs, combinations, drum kits, Multi and Global settings. Nothing is changed on the keyboard. Sounds that you edited but did not write to memory are not included. This takes about 20 seconds; then you choose what to save.",self.outputs.titleOfSelectedItem,self.inputs.titleOfSelectedItem,self.channel.titleOfSelectedItem];
 [a addButtonWithTitle:@"Read"];[a addButtonWithTitle:@"Cancel"];if([a runModal]!=NSAlertFirstButtonReturn)return;
 self.captureUnsaved=NO;[self.capture setLength:0];self.captureProblems=nil;self.captureBad=NO;
 [self beginRead];
}
// Starts a reading that the user has already confirmed.
- (void)beginRead {
 NSDictionary *r=[self core:@[@"requests",self.channel.titleOfSelectedItem]];if(r[@"error"]){[self alert:r[@"error"]];return;}
 self.readItems=r[@"items"];self.readHelp=r[@"help"];self.readReplies=[NSMutableData data];self.readDone=NO;
 NSMutableArray *messages=[NSMutableArray array],*codes=[NSMutableArray array];
 for(NSDictionary *item in self.readItems){NSData *d=[[NSData alloc]initWithBase64EncodedString:item[@"message"] options:0];if(!d){[self alert:@"Invalid core response"];return;}[messages addObject:d];[codes addObject:item[@"reply"]];}
 self.reading=YES;[self startSending:messages ackCodes:codes name:@"read requests" delay:250];
 if(!self.sending)self.reading=NO;
}
- (void)acceptRead {self.accepted=YES;if(self.driverDone)[self advance];}
// Skips parts that other models may not have. Without the sounds there is no backup.
- (void)readFailed:(NSString *)reason {
 NSDictionary *item=self.readItems[self.index];
 if([item[@"optional"] boolValue]){[self log:[NSString stringWithFormat:@"WARNING: %@ is not included: %@.",item[@"name"],reason]];[self acceptRead];return;}
 [self log:[NSString stringWithFormat:@"ERROR: %@: %@.",item[@"name"],reason]];
 self.stopping=YES;if(!self.inFlight)[self finish:@"Reading stopped."];
}
- (void)handleReply:(NSData *)m {
 const UInt8 *b=m.bytes;
 if(self.stopping||!self.expected||self.accepted||m.length<6||b[0]!=0xf0||b[1]!=0x42||b[2]!=self.ackChannel||b[3]!=0x36)return;
 if(m.length==6&&(b[4]==0x24||b[4]==0x26)){[self readFailed:@"the keyboard refused the request"];return;}
 if(b[4]!=self.expected)return;
 NSDictionary *item=self.readItems[self.index];NSUInteger want=[item[@"bytes"] unsignedIntegerValue];
 if(m.length!=want){[self readFailed:[NSString stringWithFormat:@"%lu bytes instead of %lu; the MIDI cable probably lost data",(unsigned long)m.length,(unsigned long)want]];return;}
 [self.readReplies appendData:m];[self log:[NSString stringWithFormat:@"%@: complete, %lu bytes.",item[@"name"],(unsigned long)m.length]];
 [self acceptRead];
}
- (NSData *)buildBackup:(NSString *)bits {
 NSDictionary *r=[self core:@"build-backup" data:self.readReplies more:@[bits]];
 NSData *d=r[@"data"]?[[NSData alloc]initWithBase64EncodedString:r[@"data"] options:0]:nil;
 if(!d.length){[self log:[NSString stringWithFormat:@"ERROR: %@",r[@"error"]?:@"Invalid core response"]];return nil;}
 return d;
}
- (void)showBackup {
 NSDictionary *r=[self core:@"inspect-backup" data:self.readReplies more:@[]];
 if(r[@"error"]){[self log:[NSString stringWithFormat:@"ERROR: %@",r[@"error"]]];[self alert:r[@"error"]];return;}
 BOOL multi=[r[@"multi"] boolValue],global=[r[@"global"] boolValue];NSMutableArray *extras=[NSMutableArray array];
 if(multi)[extras addObject:@"Multi setup"];if(global)[extras addObject:@"Global settings (tuning, transpose, pedals, scales, curves)"];
 NSString *bits=nil;
 if([self review:@"Contents of the keyboard" info:@"Choose what to save. Combinations need their programs and drum kits. For a safe backup, keep everything selected." data:r extras:extras buttons:@[@"Save selected…",@"Cancel"] bits:&bits]!=NSAlertFirstButtonReturn){[self log:@"Backup cancelled. Nothing was saved."];return;}
 // The core expects 203 bits: a part that was not received is never selected.
 NSString *sounds=[bits substringToIndex:201],*more=[bits substringFromIndex:201];
 NSString *m=multi?[more substringToIndex:1]:@"0",*g=global?[more substringFromIndex:more.length-1]:@"0";
 NSData *d=[self buildBackup:[NSString stringWithFormat:@"%@%@%@",sounds,m,g]];if(!d){[self alert:@"No backup was made. Select at least one item."];return;}
 [self.capture setData:d];self.captureProblems=nil;self.captureBad=NO;self.captureUnsaved=YES;
 [self log:[NSString stringWithFormat:@"Backup ready: %lu bytes.",(unsigned long)d.length]];[self update];[self saveCapture:nil];
}
// Received data reaches inputBytes: through CoreMIDI and then the main queue, so the last bytes can still be
// on their way when Stop is clicked. Keep listening briefly, disconnect, and let the queued data in before finishing.
- (void)stopCapture {
 if(self.captureStopping)return;
 self.captureStopping=YES;[self log:@"Stopping capture..."];[self update];
 dispatch_after(dispatch_time(DISPATCH_TIME_NOW,500*NSEC_PER_MSEC),dispatch_get_main_queue(),^{
  [self disconnect];
  dispatch_async(dispatch_get_main_queue(),^{[self finishCapture];});
 });
}
// A cable that loses bytes can still deliver a correctly framed message. The shared core knows the size of complete banks.
- (void)checkCapture {
 NSDictionary *r=[self core:@"split" data:self.capture more:@[]];
 if(r[@"error"]){self.captureProblems=[NSString stringWithFormat:@"The capture could not be checked: %@",r[@"error"]];[self log:[@"WARNING: " stringByAppendingString:self.captureProblems]];return;}
 for(NSString *line in r[@"found"])[self log:line];
 for(NSString *line in r[@"problems"])[self log:[NSString stringWithFormat:@"WARNING: %@. Data was lost; receive it again.",line]];
 self.captureProblems=[r[@"problems"] componentsJoinedByString:@"; "];
}
- (void)finishCapture {
 self.receiving=NO;self.captureStopping=NO;self.generation++;
 if(self.partial.length)self.captureBad=YES;
 self.captureUnsaved=!self.captureBad&&self.capture.length>0;
 if(self.captureBad)[self log:@"Capture incomplete or malformed; cannot save."];
 else if(!self.capture.length)[self log:@"Capture stopped. No SysEx data was received."];
 else {[self log:[NSString stringWithFormat:@"Capture stopped: %lu bytes. Verify the backup before writing.",(unsigned long)self.capture.length]];[self checkCapture];}
 [self update];
}
- (void)stopTransfer:(id)s {if(self.receiving){[self stopCapture];}else if(self.sending){self.stopping=YES;[self log:@"Stopping after in-flight message; no further messages will be sent."];if(!self.inFlight)[self finish:self.waiting?@"Stopped waiting for the keyboard's answer. The whole file was sent.":@"Transfer stopped; partial data may have reached instrument."];}}
@end
static void Finished(MIDISysexSendRequest *r){SendContext *c=r->completionRefCon;Studio *owner=CFBridgingRelease(c->owner);NSUInteger gen=c->generation;UInt32 remaining=r->bytesToSend;free(c->bytes);free(c);dispatch_async(dispatch_get_main_queue(),^{[owner sent:gen remaining:remaining];});}
int main(int argc,const char *argv[]){@autoreleasepool{NSApplication *app=[NSApplication sharedApplication];Studio *studio=[Studio new];app.delegate=studio;[app setActivationPolicy:NSApplicationActivationPolicyRegular];[app run];}return 0;}
