#!/usr/bin/env bash
set -euo pipefail

REPO_DIR="/root/ops-platform"
BRANCH="main"

cd "$REPO_DIR"

usage() {
cat <<USAGE
用法:
  ./gitctl.sh status
  ./gitctl.sh log
  ./gitctl.sh pull
  ./gitctl.sh save "提交说明"
  ./gitctl.sh undo-last
  ./gitctl.sh rollback <commit_id>
  ./gitctl.sh tag <tag_name>
  ./gitctl.sh branch <branch_name>
  ./gitctl.sh help

说明:
  status              查看当前修改状态
  log                 查看最近提交记录
  pull                拉取远端 main
  save "说明"         add + commit + push
  undo-last           回滚最近一次提交，并推送到远端
  rollback <commit>   回滚到指定 commit，并推送到远端
  tag <tag>           创建 tag 并推送
  branch <name>       创建并切换到新分支
USAGE
}

ensure_clean_for_rollback() {
    if ! git diff --quiet || ! git diff --cached --quiet; then
        echo "当前有未提交修改，禁止回滚。"
        echo "请先执行："
        echo "  ./gitctl.sh status"
        echo "  ./gitctl.sh save \"保存当前修改\""
        exit 1
    fi
}

case "${1:-help}" in
    status)
        git status
        ;;

    log)
        git log --oneline --graph --decorate -20
        ;;

    pull)
        git pull origin "$BRANCH"
        ;;

    save)
        MSG="${2:-}"
        if [ -z "$MSG" ]; then
            echo "缺少提交说明。"
            echo "示例：./gitctl.sh save \"初始化项目结构\""
            exit 1
        fi

        git add -A

        if git diff --cached --quiet; then
            echo "没有需要提交的修改。"
            exit 0
        fi

        git commit -m "$MSG"
        git push origin "$BRANCH"
        ;;

    undo-last)
        ensure_clean_for_rollback

        echo "即将回滚最近一次提交。"
        echo "当前最新提交："
        git log --oneline -1
        echo

        read -r -p "确认回滚最近一次提交并推送到远端？输入 YES 继续: " CONFIRM
        if [ "$CONFIRM" != "YES" ]; then
            echo "已取消。"
            exit 0
        fi

        git reset --hard HEAD~1
        git push origin "$BRANCH" --force-with-lease
        ;;

    rollback)
        ensure_clean_for_rollback

        TARGET="${2:-}"
        if [ -z "$TARGET" ]; then
            echo "缺少 commit_id。"
            echo "示例：./gitctl.sh rollback abc1234"
            exit 1
        fi

        echo "即将回滚到 commit：$TARGET"
        git log --oneline -5
        echo

        read -r -p "确认 reset --hard 到该 commit 并推送到远端？输入 YES 继续: " CONFIRM
        if [ "$CONFIRM" != "YES" ]; then
            echo "已取消。"
            exit 0
        fi

        git reset --hard "$TARGET"
        git push origin "$BRANCH" --force-with-lease
        ;;

    tag)
        TAG="${2:-}"
        if [ -z "$TAG" ]; then
            echo "缺少 tag 名称。"
            echo "示例：./gitctl.sh tag v0.1.0"
            exit 1
        fi

        git tag "$TAG"
        git push origin "$TAG"
        ;;

    branch)
        NEW_BRANCH="${2:-}"
        if [ -z "$NEW_BRANCH" ]; then
            echo "缺少分支名称。"
            echo "示例：./gitctl.sh branch dev"
            exit 1
        fi

        git checkout -b "$NEW_BRANCH"
        git push -u origin "$NEW_BRANCH"
        ;;

    help|*)
        usage
        ;;
esac
