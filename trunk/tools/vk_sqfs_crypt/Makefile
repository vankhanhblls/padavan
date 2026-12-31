CC ?= gcc
CFLAGS ?= -Wall -O2 -D_FILE_OFFSET_BITS=64

all: vk_sqfs_crypt

vk_sqfs_crypt: vk_sqfs_crypt.c ../../linux-3.4.x/fs/squashfs/vk_sqfs_crypt.h ../../linux-3.4.x/fs/squashfs/vk_sqfs_key.h
	$(CC) $(CFLAGS) -o vk_sqfs_crypt vk_sqfs_crypt.c

clean:
	rm -f vk_sqfs_crypt
