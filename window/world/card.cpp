#include "card.h"
#include <algorithm>
#include <cmath>
#include <cstdint>
#include <cstdio>
#include <cstring>
#include <fstream>
#include <iterator>
#include <system_error>

namespace world {

namespace {

std::filesystem::path place; // where they are kept, if they are
std::vector<Program *> made; // those that weren't there
std::vector<std::string> used;

uint64_t sum(uint64_t h, const char *of, size_t n)
{
    for (size_t i = 0; i < n; ++i)
        h = (h ^ uint8_t(of[i])) * 0x100000001b3;
    return h;
}
uint64_t sum(uint64_t h, const std::string &of) { return sum(h, of.c_str(), of.size() + 1); }
constexpr uint64_t start = 0xcbf29ce484222325;

struct Head { uint64_t sum; uint32_t format, size; };

} // namespace

void Program::keepIn(std::filesystem::path folder) { place = std::move(folder); }

// Takes it as it was kept, if it was, and whole.
bool Program::kept()
{
    std::ifstream file(place / key_, std::ios::binary);
    Head h;
    if (!file.read(reinterpret_cast<char *>(&h), sizeof h) || h.size > 8 << 20)
        return false;
    std::string body(h.size, 0);
    if (!file.read(body.data(), h.size) || sum(sum(start, key_), body) != h.sum)
        return false;
    glProgramBinary(id_, h.format, body.data(), GLsizei(body.size()));
    GLint good = 0;
    glGetProgramiv(id_, GL_LINK_STATUS, &good);
    while (glGetError() != GL_NO_ERROR) // it may be another driver's
        ;
    return good;
}

void Program::keep()
{
    if (made.empty())
        return;
    std::error_code no;
    std::filesystem::create_directories(place, no);
    for (Program *p : std::exchange(made, {})) {
        GLint size = 0;
        glGetProgramiv(p->id_, GL_PROGRAM_BINARY_LENGTH, &size);
        std::string body(size_t(std::max(size, 0)), 0);
        GLenum format = 0;
        GLsizei is = 0;
        glGetProgramBinary(p->id_, size, &is, &format, body.data());
        if (glGetError() != GL_NO_ERROR || is <= 0)
            continue;
        body.resize(size_t(is));
        const Head h{sum(sum(start, p->key_), body), format, uint32_t(is)};
        const std::filesystem::path part = place / (p->key_ + ".part");
        std::ofstream file(part, std::ios::binary);
        file.write(reinterpret_cast<const char *>(&h), sizeof h);
        file.write(body.data(), is);
        file.close();
        if (file)
            std::filesystem::rename(part, place / p->key_, no);
    }
    for (const auto &e : std::filesystem::directory_iterator(place, no)) // of an older Afloat or another card
        if (std::find(used.begin(), used.end(), e.path().filename().string()) == used.end())
            std::filesystem::remove(e.path(), no);
}

std::string Program::make(const char *vertex, const std::string &fragment)
{
    drop();
    id_ = glCreateProgram();
    if (!place.empty()) {
        char name[32];
        uint64_t h = sum(sum(start, vertex), fragment);
        for (GLenum of : {GL_RENDERER, GL_VERSION})
            h = sum(h, reinterpret_cast<const char *>(glGetString(of)));
        std::snprintf(name, sizeof name, "drawing-%016llx", static_cast<unsigned long long>(h));
        used.push_back(key_ = name);
        if (kept())
            return {};
        glDeleteProgram(id_);
        id_ = glCreateProgram();
        glProgramParameteri(id_, GL_PROGRAM_BINARY_RETRIEVABLE_HINT, GL_TRUE);
    }
    char said[2000] = {};
    for (const auto &[kind, text] : {std::pair<GLenum, const char *>{GL_VERTEX_SHADER, vertex}, {GL_FRAGMENT_SHADER, fragment.c_str()}}) {
        const GLuint part = glCreateShader(kind);
        glShaderSource(part, 1, &text, nullptr);
        glCompileShader(part);
        GLint good = 0;
        glGetShaderiv(part, GL_COMPILE_STATUS, &good);
        if (!good)
            glGetShaderInfoLog(part, sizeof said, nullptr, said);
        glAttachShader(id_, part);
        glDeleteShader(part);
        if (!good) {
            drop();
            return said[0] ? said : "a part of the drawing doesn't compile";
        }
    }
    glLinkProgram(id_);
    GLint good = 0;
    glGetProgramiv(id_, GL_LINK_STATUS, &good);
    if (good) {
        if (!place.empty())
            made.push_back(this);
        return {};
    }
    glGetProgramInfoLog(id_, sizeof said, nullptr, said);
    drop();
    return said[0] ? said : "a part of the drawing doesn't link";
}

void Program::drop()
{
    std::erase(made, this);
    if (id_)
        glDeleteProgram(id_);
    id_ = 0;
    places_.clear();
}

GLint Program::operator[](const char *uniform)
{
    for (const auto &[name, place] : places_)
        if (name == uniform)
            return place;
    places_.emplace_back(uniform, glGetUniformLocation(id_, uniform));
    return places_.back().second;
}

GLuint texture(const Kind &k, int w, int h, const void *data)
{
    GLuint t = 0;
    glGenTextures(1, &t);
    glBindTexture(GL_TEXTURE_2D, t);
    glTexStorage2D(GL_TEXTURE_2D, k.levels, k.inside, w, h);
    if (data) {
        glPixelStorei(GL_UNPACK_ALIGNMENT, 1);
        glTexSubImage2D(GL_TEXTURE_2D, 0, 0, 0, w, h, k.outside, k.type, data);
        glPixelStorei(GL_UNPACK_ALIGNMENT, 4);
        if (k.levels > 1)
            glGenerateMipmap(GL_TEXTURE_2D);
    }
    glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_MIN_FILTER, k.levels > 1 ? GL_LINEAR_MIPMAP_LINEAR : GL_LINEAR);
    glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_MAG_FILTER, GL_LINEAR);
    glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_WRAP_S, k.edge);
    glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_WRAP_T, k.edge);
    return t;
}

bool Sheet::make(const Kind &k, int wide, int high, const Place &at)
{
    const Sheet old = *this;
    w = wide;
    h = high;
    picture = texture(k, w, h);
    glGenFramebuffers(1, &into);
    glBindFramebuffer(GL_FRAMEBUFFER, into);
    glFramebufferTexture2D(GL_FRAMEBUFFER, GL_COLOR_ATTACHMENT0, GL_TEXTURE_2D, picture, 0);
    glClearColor(0, 0, 0, 0);
    glClear(GL_COLOR_BUFFER_BIT);
    if (old.picture) {
        glBindFramebuffer(GL_READ_FRAMEBUFFER, old.into);
        const auto x = [&](int i) { return int(std::lround((at.x + i * at.wide) * w)); };
        const auto y = [&](int j) { return int(std::lround((at.y + j * at.high) * h)); };
        // Once in every direction is enough where the new view isn't more than three times as large. What lies further away
        // is water that comes in anew.
        for (int j = -1; j <= 1; ++j)
            for (int i = -1; i <= 1; ++i)
                glBlitFramebuffer(i ? old.w : 0, j ? old.h : 0, i ? 0 : old.w, j ? 0 : old.h, x(i), y(j), x(i + 1), y(j + 1), GL_COLOR_BUFFER_BIT, GL_LINEAR);
        glBindFramebuffer(GL_FRAMEBUFFER, into);
        glDeleteTextures(1, &old.picture);
        glDeleteFramebuffers(1, &old.into);
    }
    if (k.levels > 1) {
        glBindTexture(GL_TEXTURE_2D, picture);
        glGenerateMipmap(GL_TEXTURE_2D);
    }
    return old.picture != 0;
}

void Sheet::aim() const
{
    glBindFramebuffer(GL_FRAMEBUFFER, into);
    glViewport(0, 0, w, h);
}

void Sheet::drop()
{
    glDeleteTextures(1, &picture);
    glDeleteFramebuffers(1, &into);
    *this = {};
}

} // namespace world
