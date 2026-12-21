-- records.official_event_id に official_events への外部キーを付ける移行SQL。
--
-- 適用の順序(逆にすると、公式イベント以外の記録の作成と更新がすべて失敗する):
--   1. 「公式イベント無し」を NULL で書く版の API を反映する
--      (それより前の版は 0 を書くため、外部キーを付けたあとは保存できない)。
--   2. このSQLを流す。途中で失敗したら全体が取り消される。
--        psql -v ON_ERROR_STOP=1 -f db/backfill/2026-12-21-records-official-event-fk.sql
--
-- API を 1 より前の版へ戻すときは、先に外部キーを外す(NULL になった行はそのままでよい。
-- 前の版も NULL を 0 として読む):
--   ALTER TABLE records DROP CONSTRAINT records_official_event_id_fkey;

BEGIN;

-- 記録の書き込みを長く待たせないよう、ロックを取れなければあきらめる。
SET LOCAL lock_timeout = '5s';

-- 0 を NULL にしてから外部キーを付けるまでの間に、記録の書き込みを挟ませない。
LOCK TABLE records IN SHARE ROW EXCLUSIVE MODE;

-- 記録の中身を編集したわけではないので updated_at は動かさない。論理削除した行も対象にする。
UPDATE records SET official_event_id = NULL WHERE official_event_id = 0;

-- official_events に無いIDを指す記録があれば、ここで失敗する。
ALTER TABLE records
    ADD CONSTRAINT records_official_event_id_fkey
    FOREIGN KEY (official_event_id) REFERENCES official_events (id);

COMMIT;

-- 確認: zero が 0、convalidated が t ならよい。
SELECT count(*) FILTER (WHERE official_event_id = 0)     AS zero,
       count(*) FILTER (WHERE official_event_id IS NULL) AS no_official_event,
       count(official_event_id)                          AS official_event
FROM records;
SELECT conname, convalidated FROM pg_constraint WHERE conname = 'records_official_event_id_fkey';
