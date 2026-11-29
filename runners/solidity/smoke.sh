#!/bin/sh
set -eu
test "$(id -u)" != 0
cd "$(mktemp -d)"
git init -q
test -d .git
python3 -c 'assert 4 + 5 == 9'
node -e 'require("node:assert/strict").equal(4 + 5, 9)'
printf '%s\n' 'const sum: number = 4 + 5; if (sum !== 9) throw Error("sum");' > check.ts
tsc --lib es2022 --noEmit check.ts
node check.ts
bun run check.ts
printf '%s\n' 'package main' 'func main() { if 4 + 5 != 9 { panic("sum") } }' > check.go
go run check.go
printf '%s\n' 'int main(void) { return (4 + 5) != 9; }' > check.c
cc -Wall -Werror check.c -o check-c
./check-c
printf '%s\n' '#include <array>' 'int main() { return std::array<int, 2>{4, 5}[1] != 5; }' > check.cpp
c++ -std=c++17 -Wall -Werror check.cpp -o check-cpp
./check-cpp
solc --version
node /opt/grader/solidity.cjs
printf 'Runner fixtures passed on %s\n' "$(uname -m)"
