#!/bin/sh
# sh icu.sh LIBRARY: takes out of ICU's library of data what Afloat's window never asks for: names of languages, countries, currencies
# and time zones, sorting, breaking by dictionaries, transliteration and old encodings. That is 27 of its 31 MB. What letters are, how
# they join and which way they run stays; Qt breaks lines and orders both directions by tables of its own.
set -eu
lib=$1
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
# The library holds one thing, the data, in a section of its own.
set -- $(readelf --dyn-syms -W "$lib" | awk '$8 ~ /^icudt[0-9]+_dat$/ {print $8, $2, $3}')
[ $# = 3 ] || { echo "icu: $lib isn't as expected" >&2; exit 1; }
symbol=$1 name=${1%_dat}l
set -- $(readelf -SW "$lib" | sed 's/^ *\[ *[0-9]*\] *//' | awk '$1 == ".rodata" {print $3, $4, $5}') "$2" "$3"
[ "$1" = "$4" ] || { echo "icu: $lib isn't as expected" >&2; exit 1; }
tail -c +$((0x$2 + 1)) "$lib" | head -c $(($5)) >"$tmp/$name.dat"
icupkg -l "$tmp/$name.dat" >"$tmp/all"
awk -F/ '
	{ file = $NF }
	NF > 1 && $1 == "brkitr" { print; next }
	NF > 1 && file !~ /^(root|pool|res_index|supplementalData|tzdbNames)\.res$|^ucadata\.icu$/ { print; next }
	NF == 1 && /\.(cnv|spp|cfu)$|^unames\.icu$|^cnvalias\.icu$/ { print; next }
	NF == 1 && /^[a-z][a-z][a-z]?(_[A-Za-z0-9_]+)?\.res$/ && !/^en(_US)?\.res$/ { print }
' "$tmp/all" >"$tmp/gone.txt"
mkdir "$tmp/new"
icupkg -r "$tmp/gone.txt" "$tmp/$name.dat" "$tmp/new/$name.dat"
cat >"$tmp/data.s" <<END
	.section .rodata
	.balign 16
	.globl $symbol
	.type $symbol, @object
$symbol:
	.incbin "$tmp/new/$name.dat"
	.size $symbol, .-$symbol
	.section .note.GNU-stack, "", @progbits
END
gcc -shared -nostdlib -Wl,-soname,"$(basename "$lib")" -o "$tmp/lib" "$tmp/data.s"
strip --strip-unneeded "$tmp/lib"
cat "$tmp/lib" >"$lib"
echo "ICU's data: $(wc -l <"$tmp/gone.txt") of $(wc -l <"$tmp/all") parts taken out, $(($(stat -c %s "$lib") / 1024)) KB left"
