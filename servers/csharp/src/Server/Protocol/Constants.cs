namespace MpBench.Protocol;

// Values must match protocol/constants.json. A unit test checks this.
public static class Constants
{
    public const byte Version = 1;
    public const int HeaderBytes = 31;
    public const int MaxPacketBytes = 1200;
    public const int MaxPayloadBytes = MaxPacketBytes - HeaderBytes;
    public const int JoinPayloadBytes = 1;
    public const int RoomSize = 50;
    public const int RoomSenderBytes = 4;
    public const byte FlagReliable = 1;
    public const byte FlagFragment = 2;
    // The fragment bit is reserved and rejected in version 1.
    public const byte AllowedFlags = FlagReliable;
}
