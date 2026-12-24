using System.Buffers;
using System.Text.Json;

namespace MpBench.Logging;

public enum Level
{
    Debug,
    Info,
    Warn,
    Error,
}

// JSON lines on stderr. Each line has time, level, msg and service, then the fields in key and value pairs.
public static class Log
{
    private static readonly Dictionary<string, Level> LevelsByName = new(StringComparer.OrdinalIgnoreCase)
    {
        ["debug"] = Level.Debug,
        ["info"] = Level.Info,
        ["warn"] = Level.Warn,
        ["error"] = Level.Error,
    };

    private static readonly Dictionary<Level, string> LevelNames = new()
    {
        [Level.Debug] = "DEBUG",
        [Level.Info] = "INFO",
        [Level.Warn] = "WARN",
        [Level.Error] = "ERROR",
    };

    private const string TimeFormat = "yyyy-MM-dd'T'HH:mm:ss.ffffff'Z'";
    private static readonly object Gate = new();
    private static Stream output = Console.OpenStandardError();
    private static string service = "server";
    private static Level minimum = Level.Info;

    public static void Configure(string serviceName, string levelName, Stream? stream = null)
    {
        if (!LevelsByName.TryGetValue(levelName, out var level))
        {
            throw new ArgumentException($"log level \"{levelName}\" must be debug, info, warn or error");
        }
        service = serviceName;
        minimum = level;
        if (stream is not null) output = stream;
    }

    public static void Debug(string message, params object?[] fields) => Write(Level.Debug, message, fields);
    public static void Info(string message, params object?[] fields) => Write(Level.Info, message, fields);
    public static void Warn(string message, params object?[] fields) => Write(Level.Warn, message, fields);
    public static void Error(string message, params object?[] fields) => Write(Level.Error, message, fields);

    public static void Write(Level level, string message, object?[] fields)
    {
        if (level < minimum) return;
        var buffer = new ArrayBufferWriter<byte>();
        using (var json = new Utf8JsonWriter(buffer))
        {
            json.WriteStartObject();
            json.WriteString("time", DateTime.UtcNow.ToString(TimeFormat));
            json.WriteString("level", LevelNames[level]);
            json.WriteString("msg", message);
            json.WriteString("service", service);
            WriteFields(json, fields);
            json.WriteEndObject();
        }
        buffer.GetSpan(1)[0] = (byte)'\n';
        buffer.Advance(1);
        lock (Gate)
        {
            output.Write(buffer.WrittenSpan);
            output.Flush();
        }
    }

    private static void WriteFields(Utf8JsonWriter json, object?[] fields)
    {
        for (int index = 0; index + 1 < fields.Length; index += 2)
        {
            json.WritePropertyName(fields[index]?.ToString() ?? string.Empty);
            WriteValue(json, fields[index + 1]);
        }
    }

    private static void WriteValue(Utf8JsonWriter json, object? value)
    {
        switch (value)
        {
            case null: json.WriteNullValue(); break;
            case bool flag: json.WriteBooleanValue(flag); break;
            case int or uint or long or ulong or short or ushort or byte:
                json.WriteRawValue(Convert.ToString(value, System.Globalization.CultureInfo.InvariantCulture)!);
                break;
            default: json.WriteStringValue(value.ToString()); break;
        }
    }
}
