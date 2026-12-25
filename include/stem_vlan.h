/*
 * stem_vlan.h - VLAN tags in a frame, for the test master and the reflector
 *
 * The tag lies between the addresses and the EtherType. From the EtherType on, a
 * tagged frame is an untagged one that starts VLAN_HDR_LEN later, so nothing else
 * needs to know of tags: moving the addresses makes the one into the other.
 */

#ifndef STEM_VLAN_H
#define STEM_VLAN_H

#include <stdbool.h>
#include <stdint.h>
#include <string.h>

#ifdef __linux__
#include <linux/if_ether.h>
#endif
#ifndef ETH_P_8021Q
#define ETH_P_8021Q 0x8100
#endif
#ifndef ETH_P_8021AD
#define ETH_P_8021AD 0x88A8
#endif

#define VLAN_HDR_LEN 4

/* The two addresses, and with them where a tag or an EtherType begins. */
#define VLAN_ADDRESSES_LEN 12

#define VLAN_ID_MAX         4094
#define VLAN_ID_MASK        0x0fff
#define VLAN_PRIORITY_MAX   7
#define VLAN_PRIORITY_SHIFT 13
#define VLAN_DROP_ELIGIBLE  0x1000U

/* A tag as it is on the wire, 0 for none: the EtherType that says it is one, the
 * priority, the drop-eligible bit and the VLAN. */
typedef uint32_t vlan_tag_t;

/* The tags of a received frame. A path may put one of its own before the sender's. */
typedef struct {
    vlan_tag_t outer;
    vlan_tag_t inner; /* 0 without a second one */
} vlan_tags_t;

static inline vlan_tag_t vlan_tag(uint16_t tpid, uint16_t tci)
{
    return (vlan_tag_t)tpid << 16 | tci;
}

/* The tag in a frame, 0 for none. */
static inline vlan_tag_t vlan_tag_of(const uint8_t *data, uint32_t len)
{
    if (len < VLAN_ADDRESSES_LEN + VLAN_HDR_LEN + 2) {
        return 0;
    }
    const uint8_t *at   = data + VLAN_ADDRESSES_LEN;
    const uint16_t tpid = (uint16_t)(at[0] << 8 | at[1]);
    if (tpid != ETH_P_8021Q && tpid != ETH_P_8021AD) {
        return 0;
    }
    return vlan_tag(tpid, (uint16_t)(at[2] << 8 | at[3]));
}

/* Takes the tag out of a frame that has one. The untagged frame starts VLAN_HDR_LEN
 * after data and is that much shorter. */
static inline uint8_t *vlan_untag(uint8_t *data)
{
    memmove(data + VLAN_HDR_LEN, data, VLAN_ADDRESSES_LEN);
    return data + VLAN_HDR_LEN;
}

/* Puts tag into the untagged frame that starts VLAN_HDR_LEN after data. */
static inline void vlan_put_tag(uint8_t *data, vlan_tag_t tag)
{
    memmove(data, data + VLAN_HDR_LEN, VLAN_ADDRESSES_LEN);
    for (int i = 0; i < VLAN_HDR_LEN; i++) {
        data[VLAN_ADDRESSES_LEN + i] = (uint8_t)(tag >> (24 - 8 * i));
    }
}

#endif /* STEM_VLAN_H */
