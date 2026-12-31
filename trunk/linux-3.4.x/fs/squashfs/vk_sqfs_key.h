#ifndef _VK_SQFS_KEY_H
#define _VK_SQFS_KEY_H

/*
 * Default build-time placeholder key (overwritten with a fresh random 256-bit key
 * from /dev/urandom by trunk/build_firmware_modify on every firmware build).
 */
#define VK_SQFS_K0   0x7B3E91C452D8A61FULL
#define VK_SQFS_K1   0xC4A92E71B83D50E7ULL
#define VK_SQFS_K2   0x56D18F3AE9042C7BULL
#define VK_SQFS_K3   0xE1946B203F7C8A53ULL
#define VK_SQFS_SALT 0x9E3779B97F4A7C15ULL

#endif /* _VK_SQFS_KEY_H */
