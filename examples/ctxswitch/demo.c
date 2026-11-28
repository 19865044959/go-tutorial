#include <stdio.h>
#include <ucontext.h>

static ucontext_t main_ctx, a_ctx, b_ctx;
static char a_stack[64 * 1024];
static char b_stack[64 * 1024];

void a(void) {
    for (int i = 0; i < 3; i++) {
        printf("A%d\n", i);
        swapcontext(&a_ctx, &b_ctx);   /* 保存 A 的寄存器到 a_ctx，恢复到 b_ctx */
    }
    swapcontext(&a_ctx, &main_ctx);
}

void b(void) {
    for (int i = 0; i < 3; i++) {
        printf("B%d\n", i);
        swapcontext(&b_ctx, &a_ctx);
    }
    swapcontext(&b_ctx, &main_ctx);
}

int main(void) {
    getcontext(&a_ctx);
    a_ctx.uc_stack.ss_sp = a_stack;
    a_ctx.uc_stack.ss_size = sizeof a_stack;
    a_ctx.uc_link = &main_ctx;
    makecontext(&a_ctx, a, 0);

    getcontext(&b_ctx);
    b_ctx.uc_stack.ss_sp = b_stack;
    b_ctx.uc_stack.ss_size = sizeof b_stack;
    b_ctx.uc_link = &main_ctx;
    makecontext(&b_ctx, b, 0);

    swapcontext(&main_ctx, &a_ctx);   /* 进入 A */
    printf("done\n");
    return 0;
}
