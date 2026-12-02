SELECT 'CREATE DATABASE aero_kube_ai'
WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = 'aero_kube_ai')\gexec
