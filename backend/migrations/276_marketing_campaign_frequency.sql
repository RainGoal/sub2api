-- An authenticated session can outlive several campaigns and daily windows.
-- Account locking and campaign history still serialize claims across devices.
DROP INDEX IF EXISTS marketing_session_exposure;
