GRANT USAGE ON SCHEMA public TO tickets_app;

GRANT SELECT ON public.events, public.reservations TO tickets_app;
GRANT UPDATE (remaining) ON public.events TO tickets_app;

GRANT INSERT ON public.reservations TO tickets_app;
GRANT UPDATE (status, confirmation_at)
    ON public.reservations TO tickets_app;