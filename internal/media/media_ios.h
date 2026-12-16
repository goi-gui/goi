#ifndef GOI_MEDIA_IOS_H
#define GOI_MEDIA_IOS_H

int goi_media_probe(const char *src, double *duration, double *fps, int *width, int *height,
                    int *hasVideo, int *hasAudio, int *audioTracks, char **errmsg);
void *goi_media_open_video(const char *src, int w, int h, double offset, char **errmsg);
int goi_media_read_video(void *reader, void *dst, int bytes, char **errmsg);
void goi_media_close_video(void *reader);
void *goi_media_open_pcm(const char *src, int rate, int channels, double offset, int track, char **errmsg);
int goi_media_read_pcm(void *reader, void *dst, int bytes, int *eof, char **errmsg);
void goi_media_close_pcm(void *reader);

#endif
