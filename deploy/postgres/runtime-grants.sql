DO $roles$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'tickets_runtime') THEN
        CREATE ROLE tickets_runtime NOLOGIN;
    END IF;
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'tickets_app') THEN
        CREATE ROLE tickets_app LOGIN;
    END IF;
END
$roles$;

ALTER ROLE tickets_runtime NOLOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE;
ALTER ROLE tickets_app LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE;
GRANT tickets_runtime TO tickets_app;

GRANT USAGE ON SCHEMA public TO tickets_runtime;

GRANT SELECT ON public.events, public.reservations TO tickets_runtime;
GRANT UPDATE (remaining) ON public.events TO tickets_runtime;
GRANT INSERT ON public.reservations TO tickets_runtime;
GRANT UPDATE (status, confirmation_at) ON public.reservations TO tickets_runtime;
GRANT SELECT, INSERT, UPDATE (published_at) ON public.confirmation_outbox TO tickets_runtime;
GRANT USAGE ON SEQUENCE public.confirmation_outbox_id_seq TO tickets_runtime;
