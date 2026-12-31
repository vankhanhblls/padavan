#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include "../../linux-3.4.x/fs/squashfs/vk_sqfs_crypt.h"

#define CHUNK_SIZE 65536

static int run_self_test(void)
{
	unsigned char orig[4096], enc[4096], dec[4096];
	unsigned int i;

	for (i = 0; i < sizeof(orig); i++)
		orig[i] = (unsigned char)((i * 37 + 13) & 0xFF);
	memcpy(orig, "hsqs", 4);

	/* Encrypt in one pass */
	vk_sqfs_xor_copy(enc, orig, sizeof(orig), 0);
	if (memcmp(enc, "hsqs", 4) == 0) {
		fprintf(stderr, "SELF-TEST FAILED: magic not encrypted!\n");
		return 1;
	}

	/* Decrypt across unaligned chunks (simulating 1024-byte buffer_head + 2-byte metadata reads) */
	vk_sqfs_xor_copy(dec, enc, 96, 0);
	vk_sqfs_xor_copy(dec + 96, enc + 96, 927, 96);
	dec[1023] = vk_sqfs_crypt_byte(enc[1023], 1023);
	dec[1024] = vk_sqfs_crypt_byte(enc[1024], 1024);
	vk_sqfs_xor_copy(dec + 1025, enc + 1025, sizeof(orig) - 1025, 1025);

	if (memcmp(orig, dec, sizeof(orig)) != 0) {
		fprintf(stderr, "SELF-TEST FAILED: roundtrip mismatch!\n");
		return 1;
	}
	printf("vk_sqfs_crypt self-test PASSED (4096 bytes unaligned roundtrip OK)\n");
	return 0;
}

int main(int argc, char **argv)
{
	FILE *fp;
	unsigned char buf[CHUNK_SIZE];
	unsigned long long offset = 0;
	size_t n;

	if (argc == 2 && strcmp(argv[1], "--self-test") == 0)
		return run_self_test();

	if (argc != 2) {
		fprintf(stderr, "Usage: %s <squashfs-image-path> | --self-test\n", argv[0]);
		return 1;
	}

	fp = fopen(argv[1], "r+b");
	if (!fp) {
		perror("fopen");
		return 1;
	}

	while ((n = fread(buf, 1, sizeof(buf), fp)) > 0) {
		vk_sqfs_xor_copy(buf, buf, (unsigned int)n, offset);
		if (fseeko(fp, (off_t)offset, SEEK_SET) != 0) {
			perror("fseeko");
			fclose(fp);
			return 1;
		}
		if (fwrite(buf, 1, n, fp) != n) {
			perror("fwrite");
			fclose(fp);
			return 1;
		}
		offset += (unsigned long long)n;
		if (fseeko(fp, (off_t)offset, SEEK_SET) != 0) {
			perror("fseeko");
			fclose(fp);
			return 1;
		}
	}

	if (ferror(fp)) {
		perror("fread");
		fclose(fp);
		return 1;
	}

	fclose(fp);
	printf("vk_sqfs_crypt: encrypted %llu bytes in %s\n", offset, argv[1]);
	return 0;
}
