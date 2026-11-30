\connect aero_kube

CREATE EXTENSION IF NOT EXISTS pgmq;

DO $$
BEGIN
  IF NOT EXISTS (
    SELECT 1
    FROM pgmq.list_queues()
    WHERE queue_name = 'default'
  ) THEN
    PERFORM pgmq.create('default');
  END IF;
END
$$;
