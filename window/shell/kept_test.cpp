#include "kept.h"
#include <QFile>
#include <QTemporaryDir>
#include <cstdio>

int main()
{
    int wrong = 0;
    const auto check = [&](bool ok, const char *what) {
        if (!ok)
            wrong = 1, std::printf("FAIL %s\n", what);
    };
    const QTemporaryDir dir;
    const QString path = dir.filePath("window.json");
    check(Kept::read(path) == Kept{}, "no file isn't the usual window");
    const Kept k{900, 700, false, 1, 2, true, true};
    check(k.write(path) && Kept::read(path) == k, "it isn't remembered");
    check(QFile::permissions(path) == (QFile::ReadOwner | QFile::WriteOwner | QFile::ReadUser | QFile::WriteUser), "others may read it");
    for (const char *text : {"", "{", "[1]", "null", "{\"width\":\"x\",\"calm\":[],\"hand\":null,\"bends\":3,\"still\":1,\"light\":\"no\"}"}) {
        QFile f(path);
        check(f.open(QIODevice::WriteOnly) && f.write(text) >= 0, "the test can't write");
        f.close();
        check(Kept::read(path) == Kept{}, text);
    }
    QFile f(path);
    check(f.open(QIODevice::WriteOnly) && f.write("{\"width\":-5,\"height\":1e30,\"calm\":1e300,\"hand\":77}") > 0, "the test can't write");
    f.close();
    const Kept far = Kept::read(path);
    check(far.w == 480 && far.h >= 300 && far.h <= 16000 && far.calm == 1 && far.hand == 2, "a window of an impossible size");
    check(!k.write(dir.filePath("nowhere/window.json")), "a file that can't be written counts as written");
    std::puts(wrong ? "failed" : "passed");
    return wrong;
}
