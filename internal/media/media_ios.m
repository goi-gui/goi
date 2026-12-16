//go:build ios

#import <AVFoundation/AVFoundation.h>
#import <CoreMedia/CoreMedia.h>
#import <CoreVideo/CoreVideo.h>
#import <Accelerate/Accelerate.h>
#import <Foundation/Foundation.h>
#include <stdlib.h>
#include <string.h>
#include <stdio.h>
#include "media_ios.h"

#pragma clang diagnostic ignored "-Wdeprecated-declarations"

static char *goi_media_strdup(NSString *s) {
    if (s == nil) return NULL;
    return strdup(s.UTF8String);
}

static NSURL *goi_media_url(const char *src) {
    if (src == NULL) return nil;
    NSString *text = [NSString stringWithUTF8String:src];
    if (text.length == 0) return nil;
    if ([text containsString:@"://"]) {
        NSURL *u = [NSURL URLWithString:text];
        if (u != nil) return u;
    }
    return [NSURL fileURLWithPath:text];
}

static BOOL goi_media_load_keys(AVAsset *asset, NSArray<NSString *> *keys) {
    dispatch_semaphore_t sem = dispatch_semaphore_create(0);
    [asset loadValuesAsynchronouslyForKeys:keys completionHandler:^{
        dispatch_semaphore_signal(sem);
    }];
    dispatch_semaphore_wait(sem, DISPATCH_TIME_FOREVER);
    for (NSString *key in keys) {
        NSError *err = nil;
        if ([asset statusOfValueForKey:key error:&err] != AVKeyValueStatusLoaded) {
            return NO;
        }
    }
    return YES;
}

int goi_media_probe(const char *src, double *duration, double *fps, int *width, int *height,
                    int *hasVideo, int *hasAudio, int *audioTracks, char **errmsg) {
    if (errmsg) *errmsg = NULL;
    NSURL *url = goi_media_url(src);
    if (url == nil) {
        if (errmsg) *errmsg = goi_media_strdup(@"media: empty or invalid source");
        return 0;
    }
    AVURLAsset *asset = [AVURLAsset URLAssetWithURL:url options:@{AVURLAssetPreferPreciseDurationAndTimingKey: @YES}];
    if (!goi_media_load_keys(asset, @[@"duration", @"tracks"])) {
        if (errmsg) *errmsg = goi_media_strdup(@"media: cannot open source");
        return 0;
    }
    double secs = CMTimeGetSeconds(asset.duration);
    if (!isfinite(secs) || secs < 0) secs = 0;
    NSArray<AVAssetTrack *> *tracks = asset.tracks;
    AVAssetTrack *video = nil;
    int audio = 0;
    for (AVAssetTrack *t in tracks) {
        if ([t.mediaType isEqualToString:AVMediaTypeVideo]) {
            if (video == nil) video = t;
        } else if ([t.mediaType isEqualToString:AVMediaTypeAudio]) {
            audio++;
        }
    }
    int vw = 0, vh = 0;
    double fr = 0;
    if (video != nil) {
        CGSize size = video.naturalSize;
        vw = (int)llround(size.width);
        vh = (int)llround(size.height);
        fr = video.nominalFrameRate;
        if (fr <= 0) fr = 30.0;
        // A portrait asset reports encoded dimensions with a preferred
        // transform; swap so the node's aspect ratio matches the presentation.
        CGAffineTransform tf = video.preferredTransform;
        if (fabs(tf.b) > 0.5 || fabs(tf.c) > 0.5) {
            int tmp = vw; vw = vh; vh = tmp;
        }
        if (vw < 0) vw = -vw;
        if (vh < 0) vh = -vh;
    }
    if (video == nil && audio == 0) {
        if (errmsg) *errmsg = goi_media_strdup(@"media: no audio or video stream");
        return 0;
    }
    if (duration) *duration = secs;
    if (fps) *fps = fr;
    if (width) *width = vw;
    if (height) *height = vh;
    if (hasVideo) *hasVideo = video != nil ? 1 : 0;
    if (hasAudio) *hasAudio = audio > 0 ? 1 : 0;
    if (audioTracks) *audioTracks = audio;
    return 1;
}

// --- Video -----------------------------------------------------------------

@interface GoiVideoReader : NSObject
@property(nonatomic, strong) AVAssetReader *reader;
@property(nonatomic, strong) AVAssetReaderTrackOutput *output;
@property(nonatomic, assign) int width;
@property(nonatomic, assign) int height;
@property(nonatomic, assign) BOOL eof;
@property(nonatomic, copy) NSString *lastError;
@end

@implementation GoiVideoReader
@end

static int goi_pixel_buffer_to_rgba(CVPixelBufferRef pb, int dstW, int dstH, void *dst) {
    CVPixelBufferLockBaseAddress(pb, kCVPixelBufferLock_ReadOnly);
    void *base = CVPixelBufferGetBaseAddress(pb);
    size_t srcW = CVPixelBufferGetWidth(pb);
    size_t srcH = CVPixelBufferGetHeight(pb);
    size_t srcPitch = CVPixelBufferGetBytesPerRow(pb);
    int ok = 0;
    if (base != NULL && srcW > 0 && srcH > 0 && srcPitch >= srcW * 4) {
        vImage_Buffer src = { base, (vImagePixelCount)srcH, (vImagePixelCount)srcW, srcPitch };
        vImage_Buffer out = { dst, (vImagePixelCount)dstH, (vImagePixelCount)dstW, (vImagePixelCount)(dstW * 4) };
        vImage_Error err = vImageScale_ARGB8888(&src, &out, NULL, kvImageHighQualityResampling);
        if (err == kvImageNoError) {
            uint8_t *p = (uint8_t *)dst;
            size_t n = (size_t)dstW * (size_t)dstH;
            for (size_t i = 0; i < n; i++) {
                uint8_t b = p[i * 4];
                p[i * 4] = p[i * 4 + 2];
                p[i * 4 + 2] = b;
            }
            ok = 1;
        }
    }
    CVPixelBufferUnlockBaseAddress(pb, kCVPixelBufferLock_ReadOnly);
    return ok;
}

void *goi_media_open_video(const char *src, int w, int h, double offset, char **errmsg) {
    if (errmsg) *errmsg = NULL;
    NSURL *url = goi_media_url(src);
    if (url == nil) {
        if (errmsg) *errmsg = goi_media_strdup(@"media: invalid video source");
        return NULL;
    }
    AVURLAsset *asset = [AVURLAsset URLAssetWithURL:url options:@{AVURLAssetPreferPreciseDurationAndTimingKey: @YES}];
    if (!goi_media_load_keys(asset, @[@"tracks"])) {
        if (errmsg) *errmsg = goi_media_strdup(@"media: cannot open video source");
        return NULL;
    }
    AVAssetTrack *track = nil;
    for (AVAssetTrack *t in asset.tracks) {
        if ([t.mediaType isEqualToString:AVMediaTypeVideo]) { track = t; break; }
    }
    if (track == nil) {
        if (errmsg) *errmsg = goi_media_strdup(@"media: source has no video track");
        return NULL;
    }
    NSError *error = nil;
    AVAssetReader *reader = [[AVAssetReader alloc] initWithAsset:asset error:&error];
    if (reader == nil) {
        if (errmsg) *errmsg = goi_media_strdup(error.localizedDescription ?: @"media: cannot create reader");
        return NULL;
    }
    NSDictionary *settings = @{ (id)kCVPixelBufferPixelFormatTypeKey: @(kCVPixelFormatType_32BGRA) };
    AVAssetReaderTrackOutput *output = [[AVAssetReaderTrackOutput alloc] initWithTrack:track outputSettings:settings];
    output.alwaysCopiesSampleData = NO;
    if (![reader canAddOutput:output]) {
        if (errmsg) *errmsg = goi_media_strdup(@"media: reader rejected video output");
        return NULL;
    }
    [reader addOutput:output];
    if (offset > 0) {
        reader.timeRange = CMTimeRangeMake(CMTimeMakeWithSeconds(offset, 600), kCMTimePositiveInfinity);
    }
    if (![reader startReading]) {
        if (errmsg) *errmsg = goi_media_strdup(reader.error.localizedDescription ?: @"media: cannot start reading");
        return NULL;
    }
    GoiVideoReader *r = [GoiVideoReader new];
    r.reader = reader;
    r.output = output;
    r.width = w;
    r.height = h;
    return (__bridge_retained void *)r;
}

int goi_media_read_video(void *ptr, void *dst, int bytes, char **errmsg) {
    if (errmsg) *errmsg = NULL;
    if (ptr == NULL || dst == NULL || bytes <= 0) return 0;
    GoiVideoReader *r = (__bridge GoiVideoReader *)ptr;
    if (r.eof) return 0;
    for (;;) {
        CMSampleBufferRef sample = [r.output copyNextSampleBuffer];
        if (sample == NULL) {
            r.eof = YES;
            if (r.reader.status == AVAssetReaderStatusFailed) {
                NSString *msg = r.reader.error.localizedDescription;
                r.lastError = msg;
                if (errmsg) *errmsg = goi_media_strdup(msg ?: @"media: video decode failed");
                return -1;
            }
            return 0;
        }
        CVImageBufferRef image = CMSampleBufferGetImageBuffer(sample);
        if (image != NULL) {
            int ok = goi_pixel_buffer_to_rgba(image, r.width, r.height, dst);
            CFRelease(sample);
            if (ok) return 1;
            if (errmsg) *errmsg = goi_media_strdup(@"media: cannot scale video frame");
            return -1;
        }
        CFRelease(sample);
    }
}

void goi_media_close_video(void *ptr) {
    if (ptr == NULL) return;
    GoiVideoReader *r = (__bridge_transfer GoiVideoReader *)ptr;
    [r.reader cancelReading];
    r.output = nil;
    r.reader = nil;
}

// --- Audio -----------------------------------------------------------------

@interface GoiPcmReader : NSObject
@property(nonatomic, strong) AVAssetReader *reader;
@property(nonatomic, strong) AVAssetReaderTrackOutput *output;
@property(nonatomic, strong) NSMutableData *pending;
@property(nonatomic, assign) NSUInteger offset;
@property(nonatomic, assign) BOOL eof;
@end

@implementation GoiPcmReader
@end

void *goi_media_open_pcm(const char *src, int rate, int channels, double offset, int track, char **errmsg) {
    if (errmsg) *errmsg = NULL;
    NSURL *url = goi_media_url(src);
    if (url == nil) {
        if (errmsg) *errmsg = goi_media_strdup(@"media: invalid audio source");
        return NULL;
    }
    if (rate <= 0) rate = 48000;
    if (channels <= 0) channels = 2;
    AVURLAsset *asset = [AVURLAsset URLAssetWithURL:url options:@{AVURLAssetPreferPreciseDurationAndTimingKey: @YES}];
    if (!goi_media_load_keys(asset, @[@"tracks"])) {
        if (errmsg) *errmsg = goi_media_strdup(@"media: cannot open audio source");
        return NULL;
    }
    NSMutableArray<AVAssetTrack *> *tracks = [NSMutableArray array];
    for (AVAssetTrack *t in asset.tracks) {
        if ([t.mediaType isEqualToString:AVMediaTypeAudio]) [tracks addObject:t];
    }
    if (tracks.count == 0) {
        if (errmsg) *errmsg = goi_media_strdup(@"media: source has no audio track");
        return NULL;
    }
    if (track < 0) track = 0;
    if (track >= (int)tracks.count) track = (int)tracks.count - 1;
    NSError *error = nil;
    AVAssetReader *reader = [[AVAssetReader alloc] initWithAsset:asset error:&error];
    if (reader == nil) {
        if (errmsg) *errmsg = goi_media_strdup(error.localizedDescription ?: @"media: cannot create audio reader");
        return NULL;
    }
    NSDictionary *settings = @{
        AVFormatIDKey: @(kAudioFormatLinearPCM),
        AVSampleRateKey: @(rate),
        AVNumberOfChannelsKey: @(channels),
        AVLinearPCMBitDepthKey: @16,
        AVLinearPCMIsFloatKey: @NO,
        AVLinearPCMIsBigEndianKey: @NO,
        AVLinearPCMIsNonInterleavedKey: @NO,
    };
    AVAssetReaderTrackOutput *output = [[AVAssetReaderTrackOutput alloc] initWithTrack:tracks[track] outputSettings:settings];
    output.alwaysCopiesSampleData = NO;
    if (![reader canAddOutput:output]) {
        if (errmsg) *errmsg = goi_media_strdup(@"media: reader rejected audio output");
        return NULL;
    }
    [reader addOutput:output];
    if (offset > 0) {
        reader.timeRange = CMTimeRangeMake(CMTimeMakeWithSeconds(offset, 600), kCMTimePositiveInfinity);
    }
    if (![reader startReading]) {
        if (errmsg) *errmsg = goi_media_strdup(reader.error.localizedDescription ?: @"media: cannot start audio reading");
        return NULL;
    }
    GoiPcmReader *r = [GoiPcmReader new];
    r.reader = reader;
    r.output = output;
    r.pending = [NSMutableData data];
    return (__bridge_retained void *)r;
}

int goi_media_read_pcm(void *ptr, void *dst, int bytes, int *eof, char **errmsg) {
    if (errmsg) *errmsg = NULL;
    if (eof) *eof = 0;
    if (ptr == NULL || dst == NULL || bytes <= 0) return 0;
    GoiPcmReader *r = (__bridge GoiPcmReader *)ptr;
    uint8_t *out = (uint8_t *)dst;
    int written = 0;
    while (written < bytes) {
        NSUInteger remaining = r.pending.length - r.offset;
        if (remaining > 0) {
            NSUInteger take = (NSUInteger)(bytes - written);
            if (take > remaining) take = remaining;
            memcpy(out + written, (const uint8_t *)r.pending.bytes + r.offset, take);
            r.offset += take;
            written += (int)take;
            if (r.offset >= r.pending.length) {
                r.pending = [NSMutableData data];
                r.offset = 0;
            }
            continue;
        }
        if (r.eof) break;
        CMSampleBufferRef sample = [r.output copyNextSampleBuffer];
        if (sample == NULL) {
            r.eof = YES;
            if (r.reader.status == AVAssetReaderStatusFailed) {
                if (errmsg) *errmsg = goi_media_strdup(r.reader.error.localizedDescription ?: @"media: audio decode failed");
                return -1;
            }
            break;
        }
        CMBlockBufferRef block = CMSampleBufferGetDataBuffer(sample);
        if (block != NULL) {
            size_t length = 0;
            char *data = NULL;
            if (CMBlockBufferGetDataPointer(block, 0, NULL, &length, &data) == kCMBlockBufferNoErr && data != NULL && length > 0) {
                r.pending = [NSMutableData dataWithBytes:data length:length];
                r.offset = 0;
            }
        }
        CFRelease(sample);
    }
    if (written == 0 && r.eof) {
        if (eof) *eof = 1;
        return 0;
    }
    return written;
}

void goi_media_close_pcm(void *ptr) {
    if (ptr == NULL) return;
    GoiPcmReader *r = (__bridge_transfer GoiPcmReader *)ptr;
    [r.reader cancelReading];
    r.output = nil;
    r.reader = nil;
    r.pending = nil;
}
