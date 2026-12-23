#!/bin/bash
#
# 本体のコンテナ(core-apiserver)を、応答を止めずに作り直す。make deploy・make swap から呼ぶ。
#
# docker compose up で本体を作り直すと、古いコンテナが止まってから新しいコンテナが応答できるまで、
# nginx は 502 を返すしかない(2026-11-25〜12-23 の 29 日間で、core-apiserver の入れ替えのたびに計 12 本。
# ほとんどは webapp のサーバからの呼び出しで、その画面は取得に失敗した表示になる)。
# そこで、新しい版の「控え」を先に立てて、そちらへ流してから本体を作り直す。
#
#   1. 控え(core-apiserver-standby、127.0.0.1:8915)を新しい版で起動し、DB に届くのを確かめる
#   2. 旗のファイルを置く       → nginx はここから先の要求を控えへ流す
#   3. 本体を作り直す
#   4. 旗のファイルを消す       → 要求が本体へ戻る
#   5. 控えを消す
#
# 流す先は nginx が要求ごとに旗のファイルの有無で決める(proxy リポジトリの
# sites-enabled/vsrecorder.mobi の「入れ替えのあいだの切り替え」)。reload が要らないので sudo も要らない。
# 応答の途中の要求は切り替える前の宛先で最後まで処理されるので、切り替えのあと少し待ってから止める。
# webapp のサーバも nginx 経由でこのサーバを呼ぶので、同じ切り替えに乗る。
# cron が叩く bin/ のバッチは DB を直接読むので、入れ替えとは関係しない。
#
# 新しい版が起動しない・DB に届かないときは、1 で止まる。本体には触らないので、いまの版が応答を続ける
# (以前は、起動しない版をデプロイすると本体ごと落ちていた)。
#
# 3 で本体が立たないときは、旗を残したまま止まる。控え(新しい版)が応答を続けるので、
# 原因を直してから流し直す(控えが動いていれば、流し直しは 3 から続ける)。
# 古い版へ戻すなら、戻し先のイメージに latest を付け直して `make swap`(pull はしない)。
#
# nginx が旗を見ない環境(proxy の deploy.sh を流す前の本番、開発機)では、従来どおりその場で作り直す。
#
set -euo pipefail

cd "$(dirname "$0")/.."

SERVICE=core-apiserver
STANDBY=core-apiserver-standby
#
# 確かめる口は DB まで届く /health/db。コンテナの healthcheck(--health)は DB を見ないので、
# healthy でも DB に届かないことがある(控えは本体と別のネットワークに置くので、DB 側の接続の許可から
# 外れていないかをここで確かめる)。届かない控えへは切り替えない。
#
MAIN_URL=http://127.0.0.1:8914/api/v1beta/health/db
STANDBY_URL=http://127.0.0.1:8915/api/v1beta/health/db

# 旗の置き場。nginx の設定に書いたパスと揃える
FLAG_DIR=${DEPLOY_FLAG_DIR:-/run/vsrecorder-deploy}
FLAG=$FLAG_DIR/core-apiserver-standby
# nginx がこの旗を見る設定になっているかを確かめるファイルと、そこに書いてあるはずの旗のパス
# (nginx をコンテナで動かす試験では、nginx から見たパスが FLAG と違うので分けてある)
NGINX_SITE=${DEPLOY_NGINX_SITE:-/etc/nginx/sites-enabled/vsrecorder.mobi}
NGINX_FLAG=${DEPLOY_NGINX_FLAG:-$FLAG}
#
# 切り替えてから止めるまでに待つ秒数(応答の途中の要求を終わらせる)。
# このサーバの応答は速い(2026-12 の本番 8 日分で、5 秒を超えた要求は 2 本)。
#
DRAIN_SECONDS=${DEPLOY_DRAIN_SECONDS:-10}
#
# 控えを立てる前に要る空きメモリ(MB)。入れ替えのあいだは本体と控えが同時に動く。
# ふだんは 20MB 前後で、上限は 256MiB。同じホストに PostgreSQL が居るので、足りないときは始めない。
#
MIN_AVAILABLE_MB=${DEPLOY_MIN_AVAILABLE_MB:-300}
#
# コンテナが healthy になるのを待つ上限(秒)。healthcheck の start_period(30 秒)より長くする。
# 上限が無いと、起動に失敗して再起動を繰り返すコンテナを待ち続けて、デプロイが終わらない。
#
WAIT_TIMEOUT=${DEPLOY_WAIT_TIMEOUT:-120}

log() { echo "[deploy-swap $(date +%H:%M:%S)] $*"; }

# 控えは profiles で隠してあるので、控えを扱うときは --profile を付ける
compose() { docker compose --profile standby "$@"; }

# 動いているコンテナの ID(無ければ空)
container_id() { compose ps -q "$1" 2>/dev/null | head -n 1; }

is_healthy() {
	local id
	id=$(container_id "$1")
	[ -n "$id" ] && [ "$(docker inspect -f '{{.State.Health.Status}}' "$id" 2>/dev/null)" = healthy ]
}

# nginx を通さずに、ホストのポートから直接確かめる(nginx が使う経路と同じ)
responds() { curl -fsS -o /dev/null --max-time 10 "$1"; }

# 本体が、いまの設定とイメージで作ったものと同じなら 0
main_is_current() {
	local id image
	id=$(container_id "$SERVICE")
	[ -n "$id" ] || return 1
	image=$(compose config --images "$SERVICE" | head -n 1)
	[ "$(docker inspect -f '{{.Image}}' "$id")" = "$(docker image inspect -f '{{.Id}}' "$image")" ] || return 1
	[ "$(docker inspect -f '{{index .Config.Labels "com.docker.compose.config-hash"}}' "$id")" = "$(compose config --hash "$SERVICE" | awk '{print $2}')" ]
}

swap_supported() {
	[ -d "$FLAG_DIR" ] && [ -w "$FLAG_DIR" ] && grep -qsF "$NGINX_FLAG" "$NGINX_SITE"
}

remove_standby() {
	local id networks
	id=$(compose ps -aq "$STANDBY" 2>/dev/null | head -n 1)
	[ -n "$id" ] || return 0
	networks=$(docker inspect -f '{{range .NetworkSettings.Networks}}{{.NetworkID}} {{end}}' "$id" 2>/dev/null || true)
	compose rm -sf "$STANDBY"
	# 控え専用のネットワークは、控えを消したら要らない(残っても害は無いので、消せなくても続ける)
	for n in $networks; do docker network rm "$n" >/dev/null 2>&1 || true; done
}

if ! swap_supported; then
	log "nginx が控えへの切り替えに対応していないので、その場で作り直します(1〜2 秒のあいだ 503 になります)。"
	docker compose up -d --no-deps --wait --wait-timeout "$WAIT_TIMEOUT" "$SERVICE"
	exit 0
fi

# 同時に 2 つ流さない。あとから来たほうが、応答中の控えを消してしまう
exec 9>"$FLAG_DIR/.$SERVICE.lock"
if ! flock -n 9; then
	log "ほかの入れ替えが進行中です。終わってから流し直してください。" >&2
	exit 1
fi

#
# 途中で止まったとき(失敗・Ctrl-C・ssh の切断)に、応答に使っていない控えを動かしたままにしない。
# 控えは本体と同じようにメモリを持つので、残すと次のデプロイまで空きを減らし続ける。
# 旗があるあいだは控えが応答しているので触らない。止めるだけで消さないので、ログは読める。
#
standby_touched=""
on_exit() {
	local status=$?
	trap - EXIT
	if [ "$status" -ne 0 ] && [ -n "$standby_touched" ] && [ ! -e "$FLAG" ]; then
		log "応答に使っていない控えを止めます(消さないので、ログは読めます)。" >&2 || true
		compose stop "$STANDBY" >/dev/null 2>&1 || true
	fi
	exit "$status"
}
trap on_exit EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
trap 'exit 129' HUP

resume=""
if [ -e "$FLAG" ]; then
	if is_healthy "$STANDBY" && responds "$STANDBY_URL"; then
		log "前回の入れ替えが途中で止まっています(控えが応答中)。本体の作り直しから続けます。"
		resume=1
		standby_touched=1
	else
		log "旗が残っていますが控えが応答していません。旗を消して本体へ戻します。"
		rm -f "$FLAG"
	fi
fi

if [ -z "$resume" ]; then
	if main_is_current && is_healthy "$SERVICE"; then
		log "本体はすでにこの版・この設定で動いています。入れ替えは要りません。"
		remove_standby
		exit 0
	fi

	if [ -z "$(container_id "$SERVICE")" ]; then
		log "本体が動いていないので、そのまま起動します。"
		docker compose up -d --no-deps --wait --wait-timeout "$WAIT_TIMEOUT" "$SERVICE"
		remove_standby
		exit 0
	fi

	available_mb=$(awk '/^MemAvailable:/ {print int($2 / 1024)}' /proc/meminfo)
	if [ "$available_mb" -lt "$MIN_AVAILABLE_MB" ]; then
		log "空きメモリが ${available_mb}MB で、控えを立てるのに要る ${MIN_AVAILABLE_MB}MB に足りません。本体には触らずに止めます。" >&2
		log "それでも進めるなら make swap DEPLOY_MIN_AVAILABLE_MB=<値>、その場で作り直すなら make up(そのあいだ 503 になります)。" >&2
		exit 1
	fi

	log "1/5 控えを新しい版で起動し、DB に届くのを確かめます。"
	standby_touched=1
	if ! compose up -d --no-deps --force-recreate --wait --wait-timeout "$WAIT_TIMEOUT" "$STANDBY"; then
		log "控えが起動しません。本体には触っていないので、いまの版が応答を続けています。" >&2
		log "ログ: journalctl -t core-apiserver --since '5 min ago' | tail -50" >&2
		exit 1
	fi
	if ! responds "$STANDBY_URL"; then
		log "控えが $STANDBY_URL に応答しません(DB に届いていない可能性があります)。本体には触らずに止めます。" >&2
		exit 1
	fi

	log "2/5 要求を控えへ切り替えます(${DRAIN_SECONDS} 秒待って、本体が受けた要求を終わらせます)。"
	touch "$FLAG"
	sleep "$DRAIN_SECONDS"
fi

#
# 本体を止める前に、控えがまだ応答しているのを確かめる。待っているあいだに控えが落ちていると、
# 本体を止めた時点で全部の要求が 502 になる。落ちていたら旗を消して、本体のまま終える。
#
if ! responds "$STANDBY_URL"; then
	rm -f "$FLAG"
	log "控えが応答しなくなりました。旗を消して本体へ戻しました(本体は作り直していません)。" >&2
	exit 1
fi

log "3/5 本体を作り直します。"
if ! docker compose up -d --no-deps --wait --wait-timeout "$WAIT_TIMEOUT" "$SERVICE" || ! responds "$MAIN_URL"; then
	log "本体が起動しません。控え(新しい版)が応答を続けています。旗は残してあります: $FLAG" >&2
	log "原因を直してから、もう一度 make deploy を流してください(本体の作り直しから続けます)。" >&2
	exit 1
fi

log "4/5 要求を本体へ戻します(${DRAIN_SECONDS} 秒待って、控えが受けた要求を終わらせます)。"
rm -f "$FLAG"
sleep "$DRAIN_SECONDS"

log "5/5 控えを消します。"
remove_standby

log "入れ替えが終わりました。"
