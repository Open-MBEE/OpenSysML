package subprocess

import (
	"context"
	"os/exec"
	"sync"
	"time"
)

const WaitDelay = time.Second

// Start binds an exec.Command's process tree to ctx. Call its wait function once.
func Start(ctx context.Context, cmd *exec.Cmd) (wait func() error, err error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var tree Tree
	tree.Prepare(cmd)
	if cmd.WaitDelay == 0 {
		cmd.WaitDelay = WaitDelay
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	if err := tree.Adopt(cmd); err != nil {
		tree.Kill(cmd)
		_ = cmd.Wait()
		tree.Release()
		return nil, err
	}
	kill := sync.OnceFunc(func() { tree.Kill(cmd) })
	stop := context.AfterFunc(ctx, kill)
	return func() error {
		err := cmd.Wait()
		stop()
		kill()
		tree.Release()
		if err == nil {
			err = ctx.Err()
		}
		return err
	}, nil
}

func Run(ctx context.Context, cmd *exec.Cmd) error {
	wait, err := Start(ctx, cmd)
	if err != nil {
		return err
	}
	return wait()
}
