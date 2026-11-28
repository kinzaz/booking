CREATE ROLE tickets_runtime NOLOGIN;

GRANT USAGE ON SCHEMA public TO tickets_runtime;

GRANT SELECT ON public.events, public.reservations TO tickets_runtime;
GRANT UPDATE (remaining) ON public.events TO tickets_runtime;
GRANT INSERT ON public.reservations TO tickets_runtime;
GRANT UPDATE (status, confirmation_at) ON public.reservations TO tickets_runtime;