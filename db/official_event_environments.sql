-- 公式イベントの環境の例外(official_event_environments)の登録データ。
-- 表の定義と、例外を持つ理由は db/schema.sql と adr/official-event-environment-override.md を参照。
--
-- db/schema.sql と分けてあるのは、参照先の official_events が import-officialevent-bat の
-- 取り込みで入るため。schema.sql を流す時点(空のDB)では行が無く、同じファイルに書くと
-- 外部キー違反で1件も入らない。
--
-- 流すタイミング:
--   新規構築   … schema.sql を流し、official_events を取り込んだ「後」にこのファイルを流す。
--   例外の追加 … このファイルに追記し、本番へこのファイルを丸ごと流す。
--
--     psql -v ON_ERROR_STOP=1 -f db/official_event_environments.sql
--
-- 何度流してもよい(登録済みの行は環境IDを書き直すだけ)。値を直したいときも、ここを直して
-- 流し直せば反映される。行を消したいときだけは、ここから消したうえで本番で DELETE する。
--
-- 外部キー違反で止まったら、イベントIDの誤りか、official_events の取り込みがまだの印。
-- 黙って飛ばさないよう、存在確認(WHERE EXISTS)は付けていない。

-- チャンピオンズリーグ2027 横浜(2026-09-20〜22)。30th CELEBRATION(m6a, 2026-09-16〜)の
-- 発売後の開催だが、カードプールはストームエメラルダ(m6)まで。
INSERT INTO official_event_environments VALUES (1112094, 'm6') ON CONFLICT (official_event_id) DO UPDATE SET environment_id = EXCLUDED.environment_id; -- ボランティアジャッジ募集
INSERT INTO official_event_environments VALUES (1141900, 'm6') ON CONFLICT (official_event_id) DO UPDATE SET environment_id = EXCLUDED.environment_id; -- ボランティアジャッジ募集
INSERT INTO official_event_environments VALUES (1141901, 'm6') ON CONFLICT (official_event_id) DO UPDATE SET environment_id = EXCLUDED.environment_id; -- ボランティアジャッジ募集
INSERT INTO official_event_environments VALUES (1141902, 'm6') ON CONFLICT (official_event_id) DO UPDATE SET environment_id = EXCLUDED.environment_id; -- ボランティアジャッジ募集

INSERT INTO official_event_environments VALUES (1113193, 'm6') ON CONFLICT (official_event_id) DO UPDATE SET environment_id = EXCLUDED.environment_id; -- マスターリーグ 1日目予選
INSERT INTO official_event_environments VALUES (1113194, 'm6') ON CONFLICT (official_event_id) DO UPDATE SET environment_id = EXCLUDED.environment_id; -- マスターリーグ 2日目予選
INSERT INTO official_event_environments VALUES (1142033, 'm6') ON CONFLICT (official_event_id) DO UPDATE SET environment_id = EXCLUDED.environment_id; -- マスターリーグ 本戦

INSERT INTO official_event_environments VALUES (1113198, 'm6') ON CONFLICT (official_event_id) DO UPDATE SET environment_id = EXCLUDED.environment_id; -- シニアリーグ 1日目大会
INSERT INTO official_event_environments VALUES (1113199, 'm6') ON CONFLICT (official_event_id) DO UPDATE SET environment_id = EXCLUDED.environment_id; -- シニアリーグ 2日目大会
INSERT INTO official_event_environments VALUES (1113200, 'm6') ON CONFLICT (official_event_id) DO UPDATE SET environment_id = EXCLUDED.environment_id; -- シニアリーグ 1日目大会or2日目大会どちらでも可

INSERT INTO official_event_environments VALUES (1113201, 'm6') ON CONFLICT (official_event_id) DO UPDATE SET environment_id = EXCLUDED.environment_id; -- ジュニアリーグ 1日目大会
INSERT INTO official_event_environments VALUES (1113202, 'm6') ON CONFLICT (official_event_id) DO UPDATE SET environment_id = EXCLUDED.environment_id; -- ジュニアリーグ 2日目大会
INSERT INTO official_event_environments VALUES (1113203, 'm6') ON CONFLICT (official_event_id) DO UPDATE SET environment_id = EXCLUDED.environment_id; -- ジュニアリーグ 1日目大会or2日目大会どちらでも可
