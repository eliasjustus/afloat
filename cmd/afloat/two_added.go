//go:build download

package main

// outsideOnly has SoundCloud and YouTube come from outside, as every other
// source: the ready-made download holds nothing that asks them, and the
// listener adds each with a press.
const outsideOnly = true
