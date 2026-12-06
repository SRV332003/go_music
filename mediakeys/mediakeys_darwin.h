#ifndef MEDIAKEYS_DARWIN_H
#define MEDIAKEYS_DARWIN_H

void mkRun(void);
void mkEnable(int toggle, int play, int pause, int next, int prev, int seek);
void mkUpdate(const char *title, double pos, double len, int paused);
void mkClear(void);

#endif
