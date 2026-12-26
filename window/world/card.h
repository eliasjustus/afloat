#pragma once
#include <GLES3/gl3.h>
#include <filesystem>
#include <string>
#include <utility>
#include <vector>

// The little that is needed to work on the graphics card. OpenGL ES 3; its context is current whenever something of this
// is called.
namespace world {

class Program {
public:
    // fragment: the whole of its text. Says what is wrong with it, or nothing.
    std::string make(const char *vertex, const std::string &fragment);
    void drop();
    GLuint id() const { return id_; }
    GLint operator[](const char *uniform);

    // Where a driver doesn't by itself: what the card made of them is kept in this folder, so that the next start needn't
    // wait for it. keep() writes down those that are new, once they have drawn: only then is all of them made.
    static void keepIn(std::filesystem::path folder);
    static void keep();

private:
    bool kept();

    GLuint id_ = 0;
    std::string key_;
    std::vector<std::pair<std::string, GLint>> places_;
};

struct Kind {
    GLenum inside, outside, type; // how it lies on the card, and how it comes there
    GLenum edge = GL_CLAMP_TO_EDGE;
    int levels = 1;
};

GLuint texture(const Kind &, int w, int h, const void *data = nullptr);

// A picture that is drawn into. Its first row is the top one.
class Sheet {
public:
    GLuint picture = 0, into = 0;
    int w = 0, h = 0;

    // Makes it, or makes it anew in another size: then what it holds is stretched, or lies at x, y (in shares of the new
    // size, wide by high of them) and goes on from there as its own mirror image. False: it wasn't there before.
    struct Place { float x = 0, y = 0, wide = 1, high = 1; };
    bool make(const Kind &, int w, int h, const Place &old);
    void aim() const;
    void drop();
};

} // namespace world
