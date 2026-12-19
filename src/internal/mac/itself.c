// Starting over as our own app, so that permissions are ours and not our terminal's.
#include <crt_externs.h>
#include <dlfcn.h>
#include <errno.h>
#include <signal.h>
#include <spawn.h>
#include <stdlib.h>

#include "mac.h"

int tl_restart(const char *path, char *const *arguments) {
    // Not in any public header, but what LLDB, iTerm2 and Firefox use for this. If
    // it's ever gone, we go on with the permissions of whoever started us.
    int (*disclaim)(posix_spawnattr_t *, int) =
        (int (*)(posix_spawnattr_t *, int))dlsym(RTLD_DEFAULT, "responsibility_spawnattrs_setdisclaim");
    if (disclaim == NULL) return ENOSYS;
    posix_spawnattr_t attributes;
    int problem = posix_spawnattr_init(&attributes);
    if (problem != 0) return problem;
    sigset_t none;
    sigemptyset(&none);
    problem = posix_spawnattr_setsigmask(&attributes, &none);
    // SETEXEC replaces this process instead of starting another, so the terminal, the
    // pipes of an AI app, signals and the exit code all keep working.
    if (problem == 0) problem = posix_spawnattr_setflags(&attributes, POSIX_SPAWN_SETEXEC | POSIX_SPAWN_SETSIGMASK);
    if (problem == 0) problem = disclaim(&attributes, 1);
    if (problem == 0) problem = posix_spawn(NULL, path, NULL, &attributes, arguments, *_NSGetEnviron());
    posix_spawnattr_destroy(&attributes);
    return problem;  // only reached if it didn't work
}
