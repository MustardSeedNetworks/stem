/*
 * test_y1564_service_ways.c - each Y.1564 service goes to its own address with its own VLAN
 * tag and DSCP value, and what the path does to those marks is told for that service alone
 */

#include "fake_clock.h"
#include "fake_platform.h"

#define SERVICES 4
#define VOICE    1
#define VIDEO    2 /* The path moves it to another VLAN and takes its DSCP value away */
#define DATA     3 /* The path takes its tag away */
#define SHARED   4 /* Has no way of its own, so it takes the one of every other test */

#define SOURCE_IP      26
#define DESTINATION_IP 30
#define TOS            15
#define SEQUENCE       (42 + 7)
#define FRAME_SIZE     512

typedef struct {
    uint8_t  mac[6];
    uint8_t  own_ip[4];
    uint16_t vlan;
    uint8_t  priority;
    int      dscp;
    uint32_t tag;
} marks_t;

static const uint8_t peer_ip[4]      = {192, 0, 2, 2};
static const uint8_t foreign_ip[4]   = {203, 0, 113, 9};
static const marks_t marks[SERVICES] = {
    {{2, 0, 0, 0, 0, 1}, {192, 0, 2, 11}, 100, 5, 46, 0x8100a064U},
    {{2, 0, 0, 0, 0, 2}, {192, 0, 2, 12}, 200, 0, 26, 0x810000c8U},
    {{2, 0, 0, 0, 0, 3}, {192, 0, 2, 13}, 100, 1, -1, 0x81002064U},
    {{2, 0, 0, 0, 0, 4}, {192, 0, 2, 14}, 0, 0, 10, 0},
};

uint32_t y1564_get_service_id(const uint8_t *data, uint32_t len);

static uint64_t badly_built;
static int      failures;

static void put_back(const uint8_t *frame, uint32_t len, vlan_tag_t tag, uint64_t at_ns)
{
    uint8_t *copy = malloc(len);
    if (!copy) {
        abort();
    }
    memcpy(copy, frame, len);
    fake_echoed[fake_echoed_count++] =
        (packet_t){.data = copy, .len = len, .vlan_tag = tag, .timestamp = at_ns};
}

static int path_send(worker_ctx_t *wctx, packet_t *pkts, int count)
{
    (void)wctx;
    usleep(20);
    for (int i = 0; i < count; i++) {
        if (fake_echoed_count + 2 > FAKE_ECHO_DEPTH) {
            return i;
        }
        uint32_t       len;
        vlan_tags_t    tags;
        const uint8_t *sent    = without_tags(&pkts[i], &len, &tags);
        const uint32_t service = y1564_get_service_id(sent, len);
        const marks_t *own     = &marks[service - 1];
        if (memcmp(sent, own->mac, 6) != 0 || memcmp(sent + SOURCE_IP, own->own_ip, 4) != 0 ||
            memcmp(sent + DESTINATION_IP, peer_ip, 4) != 0 || tags.outer != own->tag ||
            tags.inner != 0 || sent[TOS] >> 2 != (own->dscp < 0 ? 0 : own->dscp) ||
            pkts[i].len + RFC2544_FCS_SIZE != FRAME_SIZE) {
            badly_built++;
        }
        uint8_t frame[FRAME_SIZE];
        memcpy(frame, sent, len);
        const uint64_t back_ns = pkts[i].timestamp + FAKE_ROUND_TRIP_NS;
        vlan_tag_t     tag     = tags.outer;
        if (service == VIDEO) {
            tag        = 0x8100012cU;
            frame[TOS] = 0;
        } else if (service == DATA) {
            tag = 0;
        }
        put_back(frame, len, tag, back_ns);
        /* Another test master's frame of the same service, with a number not seen before */
        memcpy(frame + SOURCE_IP, foreign_ip, sizeof(foreign_ip));
        frame[SEQUENCE] ^= 0x40;
        put_back(frame, len, tag, back_ns);
    }
    return count;
}

static const struct platform_ops path_ops = {
    .name             = "path",
    .init             = fake_init,
    .cleanup          = fake_cleanup,
    .send_batch       = path_send,
    .recv_batch       = fake_recv,
    .release_batch    = fake_release,
    .get_tx_timestamp = fake_timestamp,
    .get_rx_timestamp = fake_timestamp,
};

static void expect(uint32_t service, const char *what, uint64_t got, uint64_t want)
{
    if (got != want) {
        fprintf(stderr, "FAIL: service %u, %s: %llu, want %llu\n", service, what,
                (unsigned long long)got, (unsigned long long)want);
        failures++;
    }
}

static int set_way(rfc2544_ctx_t *ctx, uint32_t service)
{
    const marks_t *own = &marks[service - 1];
    return rfc2544_set_service_way(ctx, service, own->mac, own->own_ip, peer_ip, own->vlan,
                                   own->priority, own->dscp);
}

static void check_marks(const rfc2544_ctx_t *ctx, const y1564_perf_result_t *results)
{
    static const uint32_t came_as[SERVICES] = {0, 0x8100012cU, 0, 0};
    static const int      dscp_as[SERVICES] = {46, 0, -1, 10};
    for (uint32_t service = VOICE; service <= SERVICES; service++) {
        const uint64_t returned = results[service - 1].frames_rx;
        const bool     changes  = service == VIDEO || service == DATA;
        marks_seen_t   tags     = {0};
        dscp_seen_t    dscp     = {0};
        if (service == SHARED) {
            rfc2544_get_marks_seen(ctx, &tags);
            rfc2544_get_dscp_seen(ctx, &dscp);
        } else if (rfc2544_get_service_marks(ctx, service, &tags, &dscp) < 0) {
            expect(service, "has marks", 0, 1);
        }
        expect(service, "frames sent", results[service - 1].frames_tx > 0, 1);
        expect(service, "frames back", returned, results[service - 1].frames_tx);
        expect(service, "tags compared", tags.compared, service == SHARED ? 0 : returned);
        expect(service, "tags changed", tags.changed, changes ? returned : 0);
        expect(service, "changed to", tags.changed_to.outer, came_as[service - 1]);
        for (int value = 0; value < DSCP_VALUES; value++) {
            expect(service, "frames with a DSCP value", dscp.came_back[value],
                   value == dscp_as[service - 1] ? returned : 0);
        }
    }
}

static void check_refusals(rfc2544_ctx_t *ctx)
{
    const marks_t *own = &marks[0];
    marks_seen_t   tags;
    dscp_seen_t    dscp;
    expect(9, "VLAN 4095 refused",
           rfc2544_set_service_way(ctx, 9, own->mac, own->own_ip, peer_ip, 4095, 0, -1) < 0, 1);
    expect(9, "DSCP 64 refused",
           rfc2544_set_service_way(ctx, 9, own->mac, own->own_ip, peer_ip, 1, 0, 64) < 0, 1);
    expect(9, "has no way after that", rfc2544_get_service_marks(ctx, 9, &tags, &dscp) < 0, 1);
    rfc2544_clear_service_ways(ctx);
    expect(VOICE, "has no way when cleared", rfc2544_get_service_marks(ctx, 1, &tags, &dscp) < 0,
           1);
    for (uint32_t service = 1; service <= Y1564_MAX_SERVICES + 1; service++) {
        const int ret =
            rfc2544_set_service_way(ctx, service, own->mac, own->own_ip, peer_ip, 1, 0, -1);
        expect(service, "has room", ret == 0, service <= Y1564_MAX_SERVICES);
    }
    expect(VOICE, "is set again", set_way(ctx, VOICE) == 0, 1);
    expect(100, "still has no room",
           rfc2544_set_service_way(ctx, 100, own->mac, own->own_ip, peer_ip, 1, 0, -1) < 0, 1);
}

int main(void)
{
    rfc2544_ctx_t *ctx   = fake_context(true);
    const marks_t *other = &marks[SHARED - 1];
    if (!ctx || rfc2544_set_peer(ctx, other->mac, other->own_ip, peer_ip, 49152, 3842) < 0 ||
        rfc2544_set_dscp(ctx, other->dscp) < 0) {
        fprintf(stderr, "FAIL: no context\n");
        return 1;
    }
    /* The peer is looked for again when a card restarts its link. The last answer counts. */
    if (rfc2544_set_service_way(ctx, VOICE, other->mac, other->own_ip, peer_ip, 7, 0, -1) < 0 ||
        set_way(ctx, VOICE) < 0 || set_way(ctx, VIDEO) < 0 || set_way(ctx, DATA) < 0) {
        fprintf(stderr, "FAIL: rfc2544_set_service_way\n");
        return 1;
    }
    ctx->platform  = &path_ops;
    ctx->line_rate = 20000000ULL;
    y1564_service_t services[SERVICES];
    for (uint32_t s = 0; s < SERVICES; s++) {
        services[s] = (y1564_service_t){.service_id = s + 1, .frame_size = FRAME_SIZE};
        y1564_default_sla(&services[s].sla);
        services[s].sla.cir_mbps = 1.0 + s;
    }
    y1564_perf_result_t results[SERVICES];
    const int           ret = y1564_perf_test(ctx, services, SERVICES, 1, results);
    expect(0, "the test ran", ret == 0, 1);
    expect(0, "frames with other marks than their service's", badly_built, 0);
    if (ret == 0) {
        check_marks(ctx, results);
    }
    check_refusals(ctx);
    rfc2544_cleanup(ctx);
    printf("%s: test_y1564_service_ways\n", failures > 0 ? "FAIL" : "PASS");
    return failures > 0 ? 1 : 0;
}
