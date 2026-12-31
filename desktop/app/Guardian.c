// Parent pipe lifetime covers both normal Quit and unexpected GUI exit.
// This helper runs only its signed sibling and never reads a shell profile.
#include <errno.h>
#include <fcntl.h>
#include <limits.h>
#include <mach-o/dyld.h>
#include <poll.h>
#include <signal.h>
#include <spawn.h>
#include <stdio.h>
#include <string.h>
#include <sys/stat.h>
#include <sys/wait.h>
#include <unistd.h>

extern char **environ;
int main(int argc, char **argv) {
    umask(077);
    char path[PATH_MAX], *suffix;
    uint32_t len=sizeof path;
    struct stat source;
    if (argc != 3 || argv[1][0]!='/' || argv[2][0]!='/' ||
        fstat(STDIN_FILENO,&source)!=0 || !S_ISFIFO(source.st_mode) ||
        _NSGetExecutablePath(path,&len)!=0 ||
        !(suffix=strrchr(path,'/')) || strcmp(suffix,"/MinkaGuardian")!=0) return 60;
    strcpy(suffix,"/minka");
    char *args[]={path,"local","-state",argv[1],"-handoff",argv[2],NULL};
    posix_spawn_file_actions_t files;
    posix_spawnattr_t attrs;
    pid_t child=0;
    if (posix_spawn_file_actions_init(&files) ||
        posix_spawn_file_actions_addopen(&files,0,"/dev/null",O_RDONLY,0) ||
        posix_spawnattr_init(&attrs) ||
        posix_spawnattr_setflags(&attrs,POSIX_SPAWN_SETPGROUP | POSIX_SPAWN_CLOEXEC_DEFAULT) ||
        posix_spawnattr_setpgroup(&attrs,0) ||
        posix_spawn(&child,path,&files,&attrs,args,environ)) return 61;
    posix_spawn_file_actions_destroy(&files);
    posix_spawnattr_destroy(&attrs);
    int status=0;
    struct pollfd fd={.fd=0,.events=POLLIN};
    for (;;) {
        int result=waitpid(child,&status,WNOHANG);
        if(result==child || (result==-1 && errno!=EINTR)) return 62;
        int p=poll(&fd,1,150);
        if (p>0 || (p<0 && errno!=EINTR)) break;
    }
    kill(child,SIGTERM);
    for (int i=0;i<90;++i) {
        if (waitpid(child,&status,WNOHANG)==child)
            return WIFEXITED(status)&&WEXITSTATUS(status)==0 ? 0 : 63;
        usleep(100000);
    }
    // The process group was created for this child only, with no shared tty.
    kill(-child,SIGKILL);
    waitpid(child,&status,0);
    return 64;
}
