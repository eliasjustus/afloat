"""What preflight says of a tiny Afloat: every failure, and a pass only for what ran as it is now."""
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import time
import unittest

SCRIPT = Path(__file__).resolve().with_name("preflight")
NOTES = 'f, _ := os.OpenFile("%s", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); f.WriteString("%s\\n"); f.Close()'
go = ["cmd/afloat", "cmd/afloat", "engine", "one/addon", "two/addon"] # the player also as built for the download
everything, nothing = (go, 6, 50), ([], 0, 0)


class Preflight(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root, self.ran = Path(temp.name, "afloat"), Path(temp.name, "ran")
        self.env = {k: v for k, v in os.environ.items() if not k.startswith("GIT_") and k != "TMPDIR"}
        self.env.update(GIT_CONFIG_NOSYSTEM="1", GIT_CONFIG_GLOBAL=os.devnull, IN_LINE="1")
        self.write(".gitignore", "tmp/\n")
        self.write("go.mod", "module afloat\n\ngo 1.26\n")
        self.write("cmd/afloat/main.go", "package main\n\nfunc main() {}\n")
        self.go("cmd/afloat", "main")
        self.write("engine/engine.go", "package engine\n\nconst Song = 1\n")
        self.go("engine", "engine")
        for place in ("one/addon", "two/addon"): # two programs of one name
            self.write(place + "/a.go", "package addon\n")
            self.go(place, "addon", 'if raw, _ := os.ReadFile("said"); string(raw) == "bad" { t.Error("bad") }')
        self.write("window/CMakeLists.txt", """cmake_minimum_required(VERSION 3.25)
project(w CXX)
if(NOT CMAKE_BUILD_TYPE)
  set(CMAKE_BUILD_TYPE RelWithDebInfo)
endif()
foreach(name player_test kept_test drop_test strain_test things_test world_test)
  add_executable(${name} all_test.cpp)
endforeach()
add_executable(scene_test scene_test.cpp)
""")
        self.write("window/all_test.cpp", self.noted("window") + "int main(int, char **v) { ran(v[0]); }\n")
        self.write("window/word.h", '#define WORD "passed"\n')
        self.write("window/scene_test.cpp", self.noted("scene") + '''#include "word.h"
#include <cstring>
int main(int, char **v) {
    if (!strcmp(v[1], "list")) { for (int i = 0; i < 50; ++i) std::printf("p%d\\n", i); return 0; }
    ran(v[1]); std::puts(WORD);
}
''')
        self.call("git", "init", "--template=", "-q")
        self.call("git", "add", ".")

    def noted(self, what):
        return ('#include <cstdio>\nvoid ran(const char *n) { FILE *f = std::fopen("%s", "a"); const char *s = n; for (; *n; ++n) if (*n == \'/\') s = n + 1; '
                'std::fprintf(f, "%s %%s\\n", s); std::fclose(f); }\n' % (self.ran, what))

    def go(self, place, package, does=""):
        self.write(place + "/a_test.go", 'package %s\n\nimport ("os"; "testing")\n\nfunc TestIt(t *testing.T) { %s; %s }\n' % (package, NOTES % (self.ran, place), does))

    def write(self, name, data):
        path = self.root / name
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(data)
        return path

    def call(self, *args, success=True):
        done = subprocess.run(args, cwd=self.root, env=self.env, text=True, stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
        self.assertEqual(done.returncode == 0, success, done.stdout)
        return done.stdout

    def runs(self, expected, *args, success=True):
        """What ran, counted: the Go tests by name, the window's as (its programs, its parts)."""
        self.ran.unlink(missing_ok=True)
        (self.root / ".agents").mkdir(exist_ok=True)
        if not (self.root / ".agents/preflight").is_file():
            shutil.copy(SCRIPT, self.root / ".agents/preflight")
        out = self.call(".agents/preflight", *args, success=success)
        self.assertEqual("preflight: passed" in out, success)
        ran = self.ran.read_text().splitlines() if self.ran.exists() else []
        self.assertEqual((sorted(r for r in ran if " " not in r), sum(r.startswith("window ") for r in ran), sum(r.startswith("scene ") for r in ran)), expected,
                         "\n".join(line for line in out.splitlines() if "unchanged since" not in line and ": passed in" not in line))
        return out

    def test_what_runs_again(self):
        self.runs(everything)
        self.assertIn("(0 test programs and parts ran, 61 unchanged", self.runs(nothing))
        self.runs(everything, "--all")
        # One side alone, and what a test reads while it runs.
        self.write("engine/engine.go", "package engine\n\nconst Song = 2\n\nfunc Plays() bool { return Song > 1 }\n")
        self.go("engine", "engine", "Plays()")
        self.runs((["engine"], 0, 0))
        self.write("window/word.h", '#define WORD "as ever, passed"\n')
        self.runs(([], 0, 50))
        self.write("one/addon/said", "good")
        self.runs(everything)
        self.write("window/player/testdata/sample", "")
        self.runs(everything)
        self.write("window/style", "")
        self.runs(([], 6, 50))
        self.env["LANG"] = "xx_XX.UTF-8"
        self.runs(everything)
        # A program on the way that is written anew, as it was and then another one.
        tool = self.write("../bin/tool", "one")
        self.env["PATH"] = str(tool.parent) + os.pathsep + self.env["PATH"]
        self.runs(everything)
        time.sleep(.01)
        tool.write_text("one")
        self.runs(nothing)
        tool.write_text("two")
        self.runs(everything)

    def test_what_fails(self):
        """Whatever fails is told, all of it, and is no pass the next time."""
        self.write("window/word.h", '#define WORD "passed, or not"\n')
        self.write("one/addon/said", "bad")
        for again in (True, False):
            out = self.runs(everything if again else (["one/addon"], 0, 50), success=False)
            self.assertIn("\n  ./one/addon (exit 1)\n", out)
            self.assertEqual(out.count("\n  the player in the river, p"), 50)
            self.assertNotIn("./two/addon (", out)
        # What changes while a program runs is no ground for a pass, even where it is changed back.
        self.write("window/word.h", '#define WORD "passed"\n')
        self.go("one/addon", "addon", 'for _, w := range []string{"good", "bad"} { os.WriteFile("said", []byte(w), 0o600) }')
        self.runs((["one/addon"], 0, 50))
        self.runs((["one/addon"], 0, 50))
        self.go("one/addon", "addon", 'os.Mkdir("../../cmd/new", 0o700); os.Remove("../../cmd/new")')
        self.runs((["one/addon"], 0, 50))
        self.runs((["one/addon"], 0, 50))
        # What isn't built is no pass either, and the rest is tried.
        self.write("window/word.h", "#error no\n")
        self.write("one/addon/a.go", "package addon\n\nvar x int = nothing\n")
        self.write("engine/engine.go", "package engine\n\nconst Song = 3\n\nfunc Plays() bool { return Song > 1 }\n")
        out = self.runs((["engine"], 0, 0), success=False)
        self.assertIn("\n  the window's parts are built (exit ", out)
        self.assertIn("\n  Go tests are built, 3 packages (exit ", out)

    def test_the_kept_build(self):
        """A file from another day with other contents: the window is built anew."""
        old = self.write("window/word.h", '#define WORD "still passed"\n')
        self.runs(everything)
        self.assertNotIn("Building CXX", self.runs(nothing))
        old.write_text('#define WORD "not at all"\n')
        os.utime(old, (time.time() - 9000,) * 2)
        self.runs(([], 0, 50), success=False)
        old.write_text('#define WORD "still passed"\n')
        # Damaged notes are none, and what a copied folder brings along isn't its own.
        self.runs(nothing)
        for note in (self.root / "tmp/preflight/passed").iterdir():
            note.write_bytes(b"\xff")
        self.runs(everything)
        first, self.root = self.root, self.root.with_name("copy")
        shutil.copytree(first, self.root)
        self.runs((go, 0, 0)) # Go's programs know where they were built
        self.root = first
        # A run that is stopped leaves a compiler behind: the next one waits for it, and builds all of it anew.
        slow = self.write("../bin/slow", '#!/bin/sh\n[ -e "$0.off" ] || { : > "$0.on"; sleep 4; }\nexec c++ "$@"\n')
        slow.chmod(0o755)
        self.env["CXX"] = str(slow)
        one = subprocess.Popen([".agents/preflight"], cwd=self.root, env=self.env, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        while not Path(f"{slow}.on").exists():
            time.sleep(.05)
        one.kill(), one.wait()
        Path(f"{slow}.off").touch()
        self.assertIn("waiting for another one in this folder", self.call(".agents/preflight"))
        del self.env["CXX"]
        # What changes while it runs is told.
        self.go("two/addon", "addon", 'os.WriteFile("late", nil, 0o600)')
        self.assertIn("files changed while it ran", self.runs((["two/addon"], 0, 0), success=False))

    def test_the_line(self):
        """Two whole checks at once, the next one when a place is free, also where its holder was killed."""
        folder = str(self.root.parent / "line")
        env = {k: v for k, v in self.env.items() if k != "IN_LINE"}

        def comes(longest=60):
            code = ("import importlib.machinery as m, sys\np = m.SourceFileLoader('p', sys.argv[1]).load_module()\n"
                    "with p.turn(sys.argv[2], longest=int(sys.argv[3])):\n print('BEGINS', flush=True)\n with p.turn(sys.argv[2]): sys.stdin.read()\n")
            one = subprocess.Popen([sys.executable, "-I", "-B", "-W", "ignore", "-c", code, str(SCRIPT), folder, str(longest)], env=env, text=True,
                                   stdin=subprocess.PIPE, stdout=subprocess.PIPE)
            self.addCleanup(lambda: (one.kill(), one.communicate()))
            return one

        first, second = comes(), comes()
        self.assertEqual([one.stdout.readline() for one in (first, second)], ["BEGINS\n"] * 2)
        third = comes()
        self.assertIn("2 whole checks came earlier", third.stdout.readline())
        fourth = comes()
        self.assertIn("3 whole checks came earlier", fourth.stdout.readline())
        hurried = comes(1)
        self.assertIn("begins now all the same", "".join(iter(hurried.stdout.readline, "BEGINS\n")))
        for leaves, follows in ((first.kill, third), (second.stdin.close, fourth)):
            leaves()
            self.assertIn("begins after", "".join(iter(follows.stdout.readline, "BEGINS\n")))
        third.stdin.close(), fourth.stdin.close(), hurried.stdin.close()
        for one in (third, fourth, hurried):
            one.wait()
        self.assertEqual(os.listdir(folder), [])


if __name__ == "__main__":
    unittest.main()
