/* What Windows has for a script of one line: it says what stands behind the
   mark at its own end, or ends badly if that is nothing. */
#include <stdio.h>
#include <string.h>
#include <windows.h>

int main(void)
{
    static char end[4097];
    char at[1024], *last = 0;
    GetModuleFileNameA(0, at, sizeof at);
    FILE *f = fopen(at, "rb");
    if (!f || fseek(f, -4096, SEEK_END))
        return 3;
    size_t n = fread(end, 1, 4096, f);
    for (char *p = end; p + 6 <= end + n; p++)
        if (!memcmp(p, "\nSAYS\n", 6))
            last = p + 6;
    if (!last || !*last)
        return 1;
    fputs(last, stdout);
    return 0;
}
