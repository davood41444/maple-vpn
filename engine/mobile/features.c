//go:build maple_features && android && arm64

// A release app may not read /proc/self/auxv, so Go does not learn that the processor has AES instructions and encrypts
// in software, many times slower. libc knows. This runs before Go starts and fills the list that Go's start code for
// Android libraries leaves empty (engine/build.sh makes room for it and gives it the name maple_argv).
#include <stdint.h>
#include <sys/auxv.h>
#include <unistd.h>

extern uintptr_t maple_argv[] __attribute__((visibility("hidden")));

__attribute__((constructor(101))) static void features(void) {
	uintptr_t *list = maple_argv + 3;                         // after the program's name and the ends of two empty lists
	list[0] = AT_PAGESZ, list[1] = (uintptr_t)getpagesize();
	list[2] = AT_HWCAP2, list[3] = getauxval(AT_HWCAP2);
	list[4] = AT_HWCAP, list[5] = getauxval(AT_HWCAP) & ~(1UL << 11); // no CPUID: nobody needs to read the registers
}
