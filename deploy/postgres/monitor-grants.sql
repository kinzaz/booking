DO
$roles$
BEGIN
    IF NOT EXISTS (
        SELECT FROM pg_roles WHERE rolname = 'tickets_monitor'
    ) THEN
    CREATE ROLE tickets_monitor LOGIN;
    END IF;
END
$roles$;

ALTER
ROLE tickets_monitor
    LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE;

GRANT CONNECT
ON DATABASE tickets TO tickets_monitor;
GRANT pg_monitor TO tickets_monitor;