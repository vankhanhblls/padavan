#ifndef _VK_SQFS_CRYPT_H
#define _VK_SQFS_CRYPT_H

#include "vk_sqfs_key.h"

/*
 * VanKhanh Firmware SquashFS Transparent Stream Encryption (VK-SQFS-CRYPT v2)
 *
 * Shared header used identically by:
 *   1. Host build tool: trunk/tools/vk_sqfs_crypt/vk_sqfs_crypt.c
 *   2. Linux 3.4 kernel: trunk/linux-3.4.x/fs/squashfs/{block,xz_wrapper,zlib_wrapper,lzo_wrapper}.c
 *
 * Security & Compatibility Properties:
 *   - Ephemeral per-build 256-bit secret key generated from /dev/urandom (never logged or published).
 *   - 12-round 64-bit ARX stream cipher keyed by absolute 64-bit byte offset (no 64-bit division, MIPS32 safe).
 *   - Zero size overhead, zero modification to uImage/bootloader header (100% Breed/U-Boot/WebUI compatible).
 *   - Completely defeats binwalk, unsquashfs, strings, and static firmware extraction on .trx/.bin files.
 *   - Never mutates Linux kernel buffer_head data in-place (100% buffer-cache safe).
 */

static inline unsigned long long vk_sqfs_rotl64(unsigned long long x, int k)
{
	return (x << k) | (x >> (64 - k));
}

static inline unsigned long long vk_sqfs_keystream64(unsigned long long blk_idx)
{
	unsigned long long a = blk_idx ^ VK_SQFS_K0;
	unsigned long long b = (blk_idx * VK_SQFS_SALT) ^ VK_SQFS_K1;
	unsigned long long c = VK_SQFS_K2 ^ (blk_idx >> 13) ^ (blk_idx * 0xBF58476D1CE4E5B9ULL);
	unsigned long long d = VK_SQFS_K3 ^ (blk_idx << 7) ^ (blk_idx * 0x94D049BB133111EBULL);

	/* Rounds 1-4 */
	a += b; d ^= a; d = vk_sqfs_rotl64(d, 32);
	c += d; b ^= c; b = vk_sqfs_rotl64(b, 24);
	a += b; d ^= a; d = vk_sqfs_rotl64(d, 16);
	c += d; b ^= c; b = vk_sqfs_rotl64(b, 47);

	/* Rounds 5-8 */
	a += b ^ VK_SQFS_K2; d ^= a; d = vk_sqfs_rotl64(d, 31);
	c += d ^ VK_SQFS_K3; b ^= c; b = vk_sqfs_rotl64(b, 17);
	a += b ^ VK_SQFS_K0; d ^= a; d = vk_sqfs_rotl64(d, 21);
	c += d ^ VK_SQFS_K1; b ^= c; b = vk_sqfs_rotl64(b, 53);

	/* Rounds 9-12 */
	a += b; d ^= a; d = vk_sqfs_rotl64(d, 29);
	c += d; b ^= c; b = vk_sqfs_rotl64(b, 37);
	a += b; d ^= a; d = vk_sqfs_rotl64(d, 19);
	c += d; b ^= c; b = vk_sqfs_rotl64(b, 43);

	return (a ^ b) + (c ^ d);
}

static inline unsigned char vk_sqfs_crypt_byte(unsigned char b, unsigned long long pos)
{
	unsigned long long ks = vk_sqfs_keystream64(pos >> 3);
	return b ^ (unsigned char)((ks >> ((pos & 7U) * 8U)) & 0xFFU);
}

static inline void vk_sqfs_xor_copy(unsigned char *dst,
				    const unsigned char *src,
				    unsigned int len,
				    unsigned long long file_off)
{
	unsigned long long cur_blk = ~0ULL;
	unsigned long long ks = 0;
	unsigned int i;

	for (i = 0; i < len; i++) {
		unsigned long long pos = file_off + i;
		unsigned long long blk = pos >> 3;
		if (blk != cur_blk) {
			cur_blk = blk;
			ks = vk_sqfs_keystream64(blk);
		}
		dst[i] = src[i] ^ (unsigned char)((ks >> ((pos & 7U) * 8U)) & 0xFFU);
	}
}

#endif /* _VK_SQFS_CRYPT_H */
