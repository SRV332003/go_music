//go:build darwin && cgo

// The macOS side, modeled on Chromium's ui/base/now_playing: every remote
// command starts disabled, the ones the player handles are enabled with
// addTarget:action:, and the Now Playing info carries a playbackState,
// which is how macOS picks the app the media keys go to (the app that
// last started playing). All Cocoa calls run on the main queue.

#import <Cocoa/Cocoa.h>
#import <MediaPlayer/MediaPlayer.h>
#include "mediakeys_darwin.h"
#include "_cgo_export.h"

enum { cmdToggle = 1, cmdPlay, cmdPause, cmdNext, cmdPrev };

@interface MKTarget : NSObject
@end

@implementation MKTarget
- (MPRemoteCommandHandlerStatus)onCommand:(MPRemoteCommandEvent *)event {
	MPRemoteCommandCenter *cc = [MPRemoteCommandCenter sharedCommandCenter];
	MPRemoteCommand *c = event.command;
	int code = 0;
	if (c == cc.togglePlayPauseCommand) code = cmdToggle;
	else if (c == cc.playCommand) code = cmdPlay;
	else if (c == cc.pauseCommand) code = cmdPause;
	else if (c == cc.nextTrackCommand) code = cmdNext;
	else if (c == cc.previousTrackCommand) code = cmdPrev;
	if (code == 0) return MPRemoteCommandHandlerStatusCommandFailed;
	goMediaCommand(code);
	return MPRemoteCommandHandlerStatusSuccess;
}

- (MPRemoteCommandHandlerStatus)onSeek:(MPChangePlaybackPositionCommandEvent *)event {
	goMediaSeek(event.positionTime);
	return MPRemoteCommandHandlerStatusSuccess;
}
@end

static MKTarget *target;

static void setCommand(MPRemoteCommand *c, int on, SEL action) {
	[c removeTarget:target];
	c.enabled = on ? YES : NO;
	if (on) [c addTarget:target action:action];
}

static void disableAll(MPRemoteCommandCenter *cc) {
	NSArray<MPRemoteCommand *> *all = @[
		cc.playCommand, cc.pauseCommand, cc.stopCommand, cc.togglePlayPauseCommand,
		cc.nextTrackCommand, cc.previousTrackCommand,
		cc.skipForwardCommand, cc.skipBackwardCommand,
		cc.seekForwardCommand, cc.seekBackwardCommand,
		cc.changePlaybackPositionCommand, cc.changePlaybackRateCommand,
		cc.changeRepeatModeCommand, cc.changeShuffleModeCommand,
		cc.ratingCommand, cc.likeCommand, cc.dislikeCommand, cc.bookmarkCommand,
		cc.enableLanguageOptionCommand, cc.disableLanguageOptionCommand,
	];
	for (MPRemoteCommand *c in all) c.enabled = NO;
}

void mkRun(void) {
	@autoreleasepool {
		[NSApplication sharedApplication];
		// No Dock icon, no menu bar, never takes focus from the terminal.
		[NSApp setActivationPolicy:NSApplicationActivationPolicyProhibited];
		target = [MKTarget new];
		disableAll([MPRemoteCommandCenter sharedCommandCenter]);
	}
	[NSApp run];
}

void mkEnable(int toggle, int play, int pause, int next, int prev, int seek) {
	dispatch_async(dispatch_get_main_queue(), ^{
		MPRemoteCommandCenter *cc = [MPRemoteCommandCenter sharedCommandCenter];
		SEL a = @selector(onCommand:);
		setCommand(cc.togglePlayPauseCommand, toggle, a);
		setCommand(cc.playCommand, play, a);
		setCommand(cc.pauseCommand, pause, a);
		setCommand(cc.nextTrackCommand, next, a);
		setCommand(cc.previousTrackCommand, prev, a);
		setCommand(cc.changePlaybackPositionCommand, seek, @selector(onSeek:));
	});
}

void mkUpdate(const char *title, double pos, double len, int paused) {
	NSString *t = [NSString stringWithUTF8String:title];
	if (t == nil) t = @"";
	dispatch_async(dispatch_get_main_queue(), ^{
		MPNowPlayingInfoCenter *ic = [MPNowPlayingInfoCenter defaultCenter];
		ic.nowPlayingInfo = @{
			MPMediaItemPropertyTitle : t,
			MPMediaItemPropertyPlaybackDuration : @(len),
			MPNowPlayingInfoPropertyElapsedPlaybackTime : @(pos),
			MPNowPlayingInfoPropertyPlaybackRate : @(paused ? 0.0 : 1.0),
			MPNowPlayingInfoPropertyMediaType : @(MPNowPlayingInfoMediaTypeAudio),
		};
		ic.playbackState = paused ? MPNowPlayingPlaybackStatePaused : MPNowPlayingPlaybackStatePlaying;
	});
}

void mkClear(void) {
	dispatch_async(dispatch_get_main_queue(), ^{
		MPNowPlayingInfoCenter *ic = [MPNowPlayingInfoCenter defaultCenter];
		ic.nowPlayingInfo = nil;
		ic.playbackState = MPNowPlayingPlaybackStateStopped;
	});
}
