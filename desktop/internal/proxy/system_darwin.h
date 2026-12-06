#ifndef PROXYSTUDIO_SYSTEM_DARWIN_H
#define PROXYSTUDIO_SYSTEM_DARWIN_H

#include <stdlib.h>

char *ps_system_services(char **error);
char *ps_system_read(const char *service_id, char **error);
char *ps_system_prepare(const char *value, int exists, int enabled,
                        const char *http_host, int http_port,
                        const char *socks_host, int socks_port, char **error);
char *ps_system_status(const char *value, int exists, char **error);
int ps_system_equal(const char *left, int left_exists,
                    const char *right, int right_exists);
int ps_system_write(const char *service_id,
                    const char *before, int before_exists,
                    const char *after, int after_exists, char **error);

#endif
