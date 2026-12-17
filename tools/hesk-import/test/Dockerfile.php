# Test image for hesk-import. PHP=8.3-cli by default; PHP=7.4-cli tests the old floor.
ARG PHP=8.3-cli
FROM php:${PHP}
RUN docker-php-ext-install mysqli
