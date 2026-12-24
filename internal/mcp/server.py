#!/usr/bin/env python3
"""
Aionis MCP Server
Provides Model Context Protocol integration for Aionis Session API
"""

import argparse
import asyncio
import json
import logging
import os
import sys
from typing import Any, Sequence

from mcp.server import Server, NotificationOptions
from mcp.server.models import InitializationOptions
import mcp.server.stdio
import mcp.types as types

from .aionis_client import AionisSessionClient, set_request_auth_header, reset_request_auth_header
from .tools import MemoryTools, KnowledgeTools


# Configure logging
logging.basicConfig(
    level=logging.INFO,
    format='%(asctime)s - %(name)s - %(levelname)s - %(message)s'
)
logger = logging.getLogger("aionis-mcp-server")


class AionisMCPServer:
    """Aionis MCP Server implementation"""
    
    def __init__(self):
        self.server = Server("aionis-mcp-server")
        self.aionis_client = None
        self.memory_tools = None
        self.knowledge_tools = None
        
        # Get configuration from environment (AIONIS_* primary, AIONIS_* fallback)
        self.aionis_base_url = os.getenv("AIONIS_BASE_URL") or os.getenv("AIONIS_BASE_URL") or "http://localhost:8080"
        self.aionis_timeout = int(os.getenv("AIONIS_TIMEOUT") or os.getenv("AIONIS_TIMEOUT") or "30")
        
        logger.info(f"Aionis MCP Server initialized with base URL: {self.aionis_base_url}")
    
    async def setup(self, transport: str = "stdio"):
        """Setup the MCP server"""
        # Only a local stdio server may use its own key. The HTTP gateway serves other people, so each
        # caller must send their own Authorization header.
        api_key = os.getenv("AIONIS_API_KEY", "").strip() if transport == "stdio" else ""
        # Initialize Aionis client
        self.aionis_client = AionisSessionClient(
            base_url=self.aionis_base_url,
            timeout=self.aionis_timeout,
            default_auth_header=f"Bearer {api_key}" if api_key else "",
        )
        
        # Initialize tool handlers
        self.memory_tools = MemoryTools(self.aionis_client)
        self.knowledge_tools = KnowledgeTools(self.aionis_client)
        
        # Setup handlers
        await self._setup_handlers()
        
        logger.info(f"Available memory tools: {len(self.memory_tools.get_tools())}")
        logger.info(f"Available knowledge tools: {len(self.knowledge_tools.get_tools())}")
        logger.info("Aionis MCP Server setup complete")
    
    async def cleanup(self):
        """Cleanup resources"""
        if self.aionis_client:
            await self.aionis_client.close()
        logger.info("Aionis MCP Server cleanup complete")
    
    async def _setup_handlers(self):
        """Setup MCP handlers"""
        
        # List tools handler
        @self.server.list_tools()
        async def handle_list_tools() -> list[types.Tool]:
            """List available tools"""
            tools = []
            tools.extend(self.memory_tools.get_tools())
            tools.extend(self.knowledge_tools.get_tools())
            return tools
        
        # Call tool handler  
        @self.server.call_tool()
        async def handle_call_tool(
            name: str, arguments: dict[str, Any] | None
        ) -> list[types.TextContent | types.ImageContent | types.EmbeddedResource]:
            """Handle tool calls"""
            if arguments is None:
                arguments = {}
            
            logger.info(f"Tool call: {name}")  # Arguments hold private memory content
            
            try:
                # Route to appropriate tool handler
                if name == "get_memory":
                    return await self.memory_tools.handle_get_memory(arguments)
                elif name == "add_memory":
                    return await self.memory_tools.handle_add_memory(arguments)
                elif name == "search_memory":
                    return await self.memory_tools.handle_search_memory(arguments)
                elif name == "delete_memory":
                    return await self.memory_tools.handle_delete_memory(arguments)
                elif name == "search_knowledge":
                    return await self.knowledge_tools.handle_search_knowledge(arguments)
                elif name == "create_knowledge":
                    return await self.knowledge_tools.handle_create_knowledge(arguments)
                elif name == "update_knowledge":
                    return await self.knowledge_tools.handle_update_knowledge(arguments)
                elif name == "delete_knowledge":
                    return await self.knowledge_tools.handle_delete_knowledge(arguments)
                else:
                    raise ValueError(f"Unknown tool: {name}")
                    
            except Exception as e:
                logger.error(f"Error handling tool call {name}: {str(e)}")
                return [types.TextContent(
                    type="text",
                    text=f"Error: {str(e)}"
                )]
    
    async def run(self, transport: str = "stdio", host: str = "0.0.0.0", port: int = 8092):
        """Run the MCP server using stdio, sse, or streamable-http transport."""
        logger.info("Starting Aionis MCP Server (transport=%s)...", transport)

        try:
            await self.setup(transport)

            if transport == "stdio":
                async with mcp.server.stdio.stdio_server() as (read_stream, write_stream):
                    await self.server.run(
                        read_stream,
                        write_stream,
                        InitializationOptions(
                            server_name="aionis-mcp-server",
                            server_version="1.0.0",
                            capabilities=self.server.get_capabilities(
                                notification_options=NotificationOptions(),
                                experimental_capabilities={}
                            )
                        )
                    )
            elif transport in ("sse", "streamable-http"):
                await self._run_http_gateway(host=host, port=port)
            else:
                raise ValueError(f"Unsupported transport: {transport}")

        except Exception as e:
            logger.error(f"Server error: {str(e)}")
            raise

        finally:
            await self.cleanup()

    def build_http_app(self):
        """Build a Starlette ASGI app exposing SSE/HTTP MCP endpoints with Authorization forwarding."""
        from mcp.server.sse import SseServerTransport
        from starlette.applications import Starlette
        from starlette.responses import JSONResponse, Response
        from starlette.routing import Mount, Route

        sse = SseServerTransport("/messages/")
        mcp_server = self.server

        async def handle_sse(request):
            async with sse.connect_sse(request.scope, request.receive, request._send) as (read_stream, write_stream):
                await mcp_server.run(
                    read_stream,
                    write_stream,
                    InitializationOptions(
                        server_name="aionis-mcp-server",
                        server_version="1.0.0",
                        capabilities=mcp_server.get_capabilities(
                            notification_options=NotificationOptions(),
                            experimental_capabilities={}
                        )
                    )
                )
            return Response()  # Starlette needs a response object after the client disconnects

        async def handle_health(request):
            return JSONResponse({"status": "healthy", "transport": "sse"})

        app = Starlette(
            routes=[
                Route("/health", endpoint=handle_health),
                Route("/sse", endpoint=handle_sse),
                Route("/mcp", endpoint=handle_sse),
                Mount("/messages/", app=sse.handle_post_message),
            ]
        )

        class AuthForwardingMiddleware:
            def __init__(self, inner_app):
                self.inner_app = inner_app

            async def __call__(self, scope, receive, send):
                if scope["type"] == "http":
                    headers = dict(scope.get("headers") or [])
                    auth_bytes = headers.get(b"authorization", b"")
                    token = set_request_auth_header(auth_bytes.decode("latin-1"))
                    try:
                        await self.inner_app(scope, receive, send)
                    finally:
                        reset_request_auth_header(token)
                else:
                    await self.inner_app(scope, receive, send)

        return AuthForwardingMiddleware(app)

    async def _run_http_gateway(self, host: str, port: int):
        """Run the HTTP/SSE MCP gateway via Uvicorn."""
        import uvicorn

        app = self.build_http_app()
        config = uvicorn.Config(app, host=host, port=port, log_level="info")
        server = uvicorn.Server(config)
        await server.serve()


async def main():
    """Main entry point"""
    parser = argparse.ArgumentParser(description="Aionis MCP Server")
    parser.add_argument(
        "--transport",
        choices=["stdio", "sse", "streamable-http"],
        default=os.getenv("AIONIS_MCP_TRANSPORT") or os.getenv("AIONIS_MCP_TRANSPORT") or "stdio",
        help="MCP transport mode",
    )
    parser.add_argument("--host", default=os.getenv("AIONIS_MCP_HOST") or os.getenv("AIONIS_MCP_HOST") or "0.0.0.0")
    parser.add_argument("--port", type=int, default=int(os.getenv("AIONIS_MCP_PORT") or os.getenv("AIONIS_MCP_PORT") or "8092"))
    args = parser.parse_args()

    server = AionisMCPServer()
    await server.run(transport=args.transport, host=args.host, port=args.port)


if __name__ == "__main__":
    asyncio.run(main()) 